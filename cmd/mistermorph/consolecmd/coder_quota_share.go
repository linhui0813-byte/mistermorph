package consolecmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/quailyquaily/mistermorph/internal/coderusage"
	"golang.org/x/sync/singleflight"
)

const (
	grokShareQuery = "share=grok"
	// Agent switches reopen the card. Reuse a just-completed read on those switches, not
	// across a long-lived session. Every caller still rechecks both runtime attestations.
	grokShareReuse = 15 * time.Second
)

type recentGrokQuota struct {
	key   string
	until time.Time
	reply quotaReply
}

// quotaReply retains the ordinary proxy response for unshared callers and upstream errors.
type quotaReply struct {
	status  int
	raw     []byte
	err     error
	payload coderusage.QuotaPayload
}

func fetchCoderQuota(ctx context.Context, ep runtimeEndpoint, method, path string) quotaReply {
	status, raw, err := ep.Client.Proxy(ctx, method, path, nil, "")
	reply := quotaReply{status: status, raw: raw, err: err}
	if err == nil && status == http.StatusOK && json.Unmarshal(raw, &reply.payload) != nil {
		reply.payload = coderusage.QuotaPayload{}
	}
	return reply
}

func (q quotaReply) member() (coderusage.GrokQuotaShare, bool) {
	if share := q.payload.GrokShare; share != nil && share.Valid() && q.payload.Available[coderusage.BackendGrok] {
		return *share, true
	}
	return coderusage.GrokQuotaShare{}, false
}

// grokQuotaSource requires matching attestations from two distinct installations, exactly one
// marked as the source. Looking them up with each endpoint's normal runtime authorization also
// ensures an inaccessible endpoint cannot become a source or member. No names, plans or limits
// are compared. Membership probes are deliberately not cached across refreshes.
func grokQuotaSource(ctx context.Context, endpoints []runtimeEndpoint, selected runtimeEndpoint, member coderusage.GrokQuotaShare) (runtimeEndpoint, coderusage.GrokQuotaShare) {
	probes := make([]coderusage.GrokQuotaShare, len(endpoints))
	var wg sync.WaitGroup
	for i, ep := range endpoints {
		if ep.Ref == selected.Ref || ep.Client == nil {
			continue
		}
		wg.Go(func() {
			other, ok := fetchCoderQuota(ctx, ep, http.MethodGet, coderusage.QuotaPath).member()
			if ok && other.Pool == member.Pool {
				probes[i] = other
			}
		})
	}
	wg.Wait()

	var source runtimeEndpoint
	var sourceMember coderusage.GrokQuotaShare
	if member.Source {
		source, sourceMember = selected, member
	}
	seen := map[string]bool{member.InstanceID: true}
	for i, other := range probes {
		if !other.Valid() {
			continue
		}
		if seen[other.InstanceID] || (other.Source && source.Ref != "") {
			return runtimeEndpoint{}, coderusage.GrokQuotaShare{}
		}
		seen[other.InstanceID] = true
		if other.Source {
			source, sourceMember = endpoints[i], other
		}
	}
	if len(seen) < 2 {
		return runtimeEndpoint{}, coderusage.GrokQuotaShare{}
	}
	return source, sourceMember
}

// refreshSharedGrok is reached only through the authenticated Console proxy. Other coders use
// the selected runtime as before. We don't send a credential, quota, or source failure to a
// different runtime. The serialized result goes only to the user of this Console.
func (s *server) refreshSharedGrok(ctx context.Context, selected runtimeEndpoint) (int, []byte, error) {
	local := func() quotaReply { return fetchCoderQuota(ctx, selected, http.MethodPost, coderusage.QuotaRefreshPath) }
	probeCtx, cancelProbe := context.WithTimeout(ctx, 2*time.Second)
	defer cancelProbe()
	member, ok := fetchCoderQuota(probeCtx, selected, http.MethodGet, coderusage.QuotaPath).member()
	if !ok {
		reply := local()
		return reply.status, reply.raw, reply.err
	}

	s.endpointStateMu.RLock()
	endpoints := append([]runtimeEndpoint(nil), s.endpoints...)
	generation := s.endpointGeneration
	stillSelected := s.endpointByRef[selected.Ref].Client == selected.Client
	s.endpointStateMu.RUnlock()
	if !stillSelected {
		return 0, nil, fmt.Errorf("runtime endpoint changed; try the refresh again")
	}
	source, sourceMember := grokQuotaSource(probeCtx, endpoints, selected, member)
	if source.Ref == "" {
		reply := local()
		return reply.status, reply.raw, reply.err
	}

	result := s.sharedGrokReading(ctx, source, sourceMember, generation)
	selectedReply := fetchCoderQuota(ctx, selected, http.MethodPost, coderusage.QuotaRefreshPath+"?grok="+coderusage.GrokSkip)
	if selectedReply.payload.GrokMode != coderusage.GrokSkip {
		// Older runtimes ignore the filter and refresh everything; errors keep their status.
		return selectedReply.status, selectedReply.raw, selectedReply.err
	}
	var shared quotaReply
	select {
	case res := <-result:
		shared = res.Val.(quotaReply)
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}

	resultMember, memberOK := selectedReply.member()
	resultSource, sourceOK := shared.member()
	reading, hasReading := shared.freshGrok()
	s.endpointStateMu.RLock()
	sameEndpoints := generation == s.endpointGeneration
	s.endpointStateMu.RUnlock()
	if !sameEndpoints {
		return 0, nil, fmt.Errorf("runtime endpoints changed; try the refresh again")
	}

	p := &selectedReply.payload
	p.SharedGrok = memberOK && resultMember == member && sourceOK && resultSource == sourceMember && hasReading
	if p.SharedGrok {
		setGrok(p, reading, "", "")
	} else {
		fallback := shared
		if source.Ref != selected.Ref || !memberOK || resultMember != member || (sourceOK && resultSource != sourceMember) {
			// Do not pass the source's errors or notes across endpoints. Read this runtime's own
			// Grok quota instead, without refreshing its other coders a second time.
			fallback = fetchCoderQuota(ctx, selected, http.MethodPost, coderusage.QuotaRefreshPath+"?grok="+coderusage.GrokOnly)
		}
		r, _ := fallback.freshGrok()
		note, errText := fallback.payload.Notes[coderusage.BackendGrok], fallback.payload.Errors[coderusage.BackendGrok]
		if fallback.err != nil || fallback.status != http.StatusOK || fallback.payload.GrokMode != coderusage.GrokOnly {
			errText = "Grok Build quota refresh failed; try again."
		}
		setGrok(p, r, note, errText)
	}
	p.GrokMode = ""
	raw, err := json.Marshal(p)
	return selectedReply.status, raw, err
}

// Only successful, authenticated readings for this exact source can be briefly reused. A
// waiter closing its page does not cancel the bounded read another waiter may be using.
func (s *server) sharedGrokReading(ctx context.Context, source runtimeEndpoint, member coderusage.GrokQuotaShare, generation uint64) <-chan singleflight.Result {
	key := fmt.Sprintf("%d/%s/%s/%s", generation, source.Ref, member.InstanceID, member.Pool)
	return s.grokQuotaFlights.DoChan(key, func() (any, error) {
		s.grokQuotaMu.Lock()
		now := time.Now()
		for ref, cached := range s.recentGrokQuotas {
			if !now.Before(cached.until) {
				delete(s.recentGrokQuotas, ref)
			}
		}
		cached := s.recentGrokQuotas[source.Ref]
		s.grokQuotaMu.Unlock()
		if cached.key == key && now.Before(cached.until) {
			return cached.reply, nil
		}
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), coderusage.GrokReadTimeout+time.Second)
		defer cancel()
		reply := fetchCoderQuota(readCtx, source, http.MethodPost, coderusage.QuotaRefreshPath+"?grok="+coderusage.GrokOnly)
		reading, fresh := reply.freshGrok()
		if attested, ok := reply.member(); ok && attested == member && fresh {
			now := time.Now()
			until := now.Add(grokShareReuse)
			for _, window := range reading.Windows {
				if reset, err := time.Parse(time.RFC3339, window.ResetsAt); err == nil && reset.Before(until) {
					until = reset
				}
			}
			if now.Before(until) {
				s.grokQuotaMu.Lock()
				if s.recentGrokQuotas == nil {
					s.recentGrokQuotas = make(map[string]recentGrokQuota)
				}
				s.recentGrokQuotas[source.Ref] = recentGrokQuota{key: key, until: until, reply: reply}
				s.grokQuotaMu.Unlock()
			}
		}
		return reply, nil
	})
}

func (q quotaReply) freshGrok() (*coderusage.Quota, bool) {
	if q.payload.GrokMode != coderusage.GrokOnly || !q.payload.Available[coderusage.BackendGrok] ||
		q.payload.Errors[coderusage.BackendGrok] != "" || q.payload.Notes[coderusage.BackendGrok] != "" {
		return nil, false
	}
	for _, reading := range q.payload.Quotas {
		if reading.Backend == coderusage.BackendGrok && reading.Source == coderusage.SourceRead && len(reading.Windows) > 0 {
			return &reading, true
		}
	}
	return nil, false
}

func setGrok(p *coderusage.QuotaPayload, reading *coderusage.Quota, note, errText string) {
	// A filtered reply must not carry a local or stale Grok row alongside this result.
	p.Quotas = slices.DeleteFunc(p.Quotas, func(q coderusage.Quota) bool { return q.Backend == coderusage.BackendGrok })
	delete(p.Notes, coderusage.BackendGrok)
	delete(p.Errors, coderusage.BackendGrok)
	if reading != nil {
		p.Quotas = append(p.Quotas, *reading)
	}
	if note != "" {
		if p.Notes == nil {
			p.Notes = make(map[string]string)
		}
		p.Notes[coderusage.BackendGrok] = note
	}
	if errText != "" {
		if p.Errors == nil {
			p.Errors = make(map[string]string)
		}
		p.Errors[coderusage.BackendGrok] = errText
	}
}

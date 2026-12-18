package wecom

import (
	"crypto/hmac"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/quailyquaily/mistermorph/internal/fsstore"
)

type noticeSource string

const (
	factorySourceID noticeSource = "factory"
	taskSourceID    noticeSource = "task"
	maxSummaries                 = 8
	summaryLifetime              = 24 * time.Hour
)

// Preserve FT273's wire format for Factory-only grants. A pre-upgrade
// uncertain request may settle its cursor but has no facts to answer from.
type noticeGrant struct {
	ID                  string
	Cursor, Sending     factoryCheckpoint
	Request, Generation string
	Started             time.Time
	Rejected, Accepted  bool
	InFlight            *noticeFacts     `json:",omitempty"`
	Recent              []noticeFacts    `json:",omitempty"`
	Tasks               *completionQueue `json:",omitempty"`
}

type noticeFacts struct {
	Ref, Summary string
	Expires      time.Time
}

type noticeSeal struct {
	Grant *noticeGrant
	Tasks *noticeGrant `json:",omitempty"`
	MAC   string
}

func (b *binding) grant(source noticeSource) *noticeGrant {
	if b != nil {
		switch source {
		case factorySourceID:
			return b.factory
		case taskSourceID:
			return b.completions
		}
	}
	return nil
}

func (b *binding) hasNotices() bool {
	return b != nil && (b.factory != nil || b.completions != nil)
}

func (s *installationState) noticeScope() string {
	b := s.Binding
	if !s.Enabled || b == nil || s.Revision == "" || s.Credential == "" {
		return ""
	}
	return fingerprint(s.Key, strings.Join([]string{"wecom:factory:v1", s.Installation, s.Credential, s.Epoch, s.Revision, b.Handle, b.Bot, b.Organization, b.User}, "\x00"))
}

func (v noticeSeal) signature(scope string) string {
	if v.Tasks == nil {
		body, _ := json.Marshal(v.Grant)
		return fingerprint(scope, string(body))
	}
	v.MAC = ""
	body, _ := json.Marshal(v)
	return fingerprint(scope, "notices:v2\x00"+string(body))
}

func (s *store) readNotices(state *installationState) {
	scope := state.noticeScope()
	if scope == "" {
		return
	}
	var seal noticeSeal
	ok, err := fsstore.ReadJSONStrict(s.revisionPath+".factory", &seal)
	if err != nil || !ok || !hmac.Equal([]byte(seal.MAC), []byte(seal.signature(scope))) {
		return
	}
	if g := seal.Grant; g != nil && len(g.ID) == 22 && g.Tasks == nil {
		state.Binding.factory = g
	}
	if g := seal.Tasks; g != nil && len(g.ID) == 22 && g.Tasks != nil && len(g.Tasks.Pending) <= maxCompletions && len(g.Tasks.Seen) <= maxCompletionIDs {
		state.Binding.completions = g
	}
}

func (s *store) commitNotices(state *installationState) error {
	if !state.Binding.hasNotices() {
		return nil
	}
	scope := state.noticeScope()
	if scope == "" {
		return errScope
	}
	seal := noticeSeal{Grant: state.Binding.factory, Tasks: state.Binding.completions}
	seal.MAC = seal.signature(scope)
	return fsstore.WriteJSONAtomic(s.revisionPath+".factory", seal, fsstore.FileOptions{})
}

// Strip a revoked source under the old fence first. A failed pairing commit
// cannot bring its grant, pending attempts or reply context back on restart.
func (s *store) retireNotices(state *installationState, previous string, factory, tasks bool) error {
	if previous == "" {
		return nil
	}
	b := state.Binding
	if state.noticeScope() != previous && b != nil {
		b.factory, b.completions = nil, nil
	}
	if b.hasNotices() {
		if factory && b.factory == nil || tasks && b.completions == nil {
			return s.commitNotices(state)
		}
		return nil
	}
	path := s.revisionPath + ".factory"
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return errState
	}
	return os.Remove(path)
}

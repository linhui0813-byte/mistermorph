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

// Preserve the original wire format for Factory-only grants. A pre-upgrade
// uncertain request may settle its cursor but has no facts to answer from.
type noticeGrant struct {
	Board               *boardQueue `json:",omitempty"`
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
	Boards map[noticeSource]*noticeGrant `json:",omitempty"`
	Proof  *deliveryProof                `json:",omitempty"`
	Grant  *noticeGrant
	Tasks  *noticeGrant `json:",omitempty"`
	MAC    string
}

func (b *binding) grant(source noticeSource) *noticeGrant {
	if b != nil {
		switch source {
		case factorySourceID:
			return b.factory
		case taskSourceID:
			return b.completions
		default:
			return b.boards[source]
		}
	}
	return nil
}

func (b *binding) hasNotices() bool {
	return b.noticeMask() != 0
}

func (s *installationState) noticeScope() string {
	b := s.Binding
	if !s.Enabled || b == nil || b.direct == nil || b.memoryConsent == "" || s.Revision == "" || s.Credential == "" {
		return ""
	}
	return fingerprint(s.Key, strings.Join([]string{"wecom:factory:v1", s.Installation, s.Credential, s.Epoch, s.Revision, b.Handle, b.Bot, b.Organization, b.User, b.memoryConsent, b.direct.Topic}, "\x00"))
}

func (v noticeSeal) signature(scope string) string {
	if len(v.Boards) != 0 || v.Proof != nil {
		v.MAC = ""
		body, _ := json.Marshal(v)
		return fingerprint(scope, "notices:v3\x00"+string(body))
	}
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
	state.Binding.proof = seal.Proof
	for _, board := range factoryBoards {
		if g := seal.Boards[board.source()]; g != nil && len(g.ID) == 22 && g.Tasks == nil && g.Board.valid(board) {
			if state.Binding.boards == nil {
				state.Binding.boards = make(map[noticeSource]*noticeGrant)
			}
			state.Binding.boards[board.source()] = g
		}
	}
	if g := seal.Grant; g != nil && g.Board == nil && len(g.ID) == 22 && g.Tasks == nil {
		state.Binding.factory = g
	}
	if g := seal.Tasks; g != nil && g.Board == nil && len(g.ID) == 22 && g.Tasks != nil && len(g.Tasks.Pending) <= maxCompletions && len(g.Tasks.Seen) <= maxCompletionIDs {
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
	seal := noticeSeal{Proof: state.Binding.proof, Boards: state.Binding.boards, Grant: state.Binding.factory, Tasks: state.Binding.completions}
	seal.MAC = seal.signature(scope)
	return fsstore.WriteJSONAtomic(s.revisionPath+".factory", seal, fsstore.FileOptions{})
}

// Strip a revoked source under the old fence first. A failed pairing commit
// cannot bring its grant, pending attempts or reply context back on restart.
func (s *store) retireNotices(state *installationState, previous string, before uint64) error {
	if previous == "" {
		return nil
	}
	b := state.Binding
	if state.noticeScope() != previous && b != nil {
		b.factory, b.completions, b.boards, b.proof = nil, nil, nil, nil
	}
	if b.hasNotices() {
		if before&^b.noticeMask() != 0 {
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

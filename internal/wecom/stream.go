package wecom

import (
	"encoding/json"
	"time"
)

// Only the socket owner has this capability. A nil predicate means a single
// finished response per callback. Waiting never holds a lock across ticks.
type streamReady func(request string, final bool) bool

// Leave room for a final inside the five-second passive window even if an
// update ACK is lost. Only a final may proceed after this wait expires.
const progressAckWait = time.Second

// One map per connection, including subscription, heartbeat and send IDs.
// Only an unfinished passive reply can open an ID for another write.
type requestGate map[string]requestUse

type requestUse struct {
	stream    string
	waitUntil time.Time
	approval  bool
	closed    bool
}

func (g requestGate) ready(id string, final bool) bool {
	u := g[id]
	if u.closed {
		// Let a pending final record the permanent non-write and retire.
		return final
	}
	return u.waitUntil.IsZero() || (final && !time.Now().Before(u.waitUntil))
}

func (g requestGate) write(f frame, put func(frame) error) error {
	id := f.Headers.RequestID
	u, used := g[id]
	if !identifier(id) || u.closed || (used && f.Command != respond) {
		return errNotWritten
	}
	var body struct {
		MsgType string
		Stream  struct {
			ID     string
			Finish *bool
		}
	}
	if f.Command == respond {
		if f.Code != nil || json.Unmarshal(f.Body, &body) != nil || body.MsgType != "stream" ||
			!identifier(body.Stream.ID) || body.Stream.Finish == nil {
			return errNotWritten
		}
		final := *body.Stream.Finish
		if used && (u.stream != body.Stream.ID || !g.ready(id, final) || (!final && (!f.approvalUpdate || u.approval))) {
			return errNotWritten
		}
		if !final {
			u.stream, u.approval = body.Stream.ID, f.approvalUpdate
		}
	}
	// Seal on any failed or uncertain write. A successful unfinished update
	// is the only transition that can re-open the request.
	g[id] = requestUse{stream: u.stream, closed: true}
	if err := put(f); err != nil {
		return err
	}
	if f.Command == respond && !*body.Stream.Finish {
		u.waitUntil = time.Now().Add(progressAckWait)
		g[id] = u
	}
	return nil
}

// ACKs carry no sequence number. Once a callback has streamed, even a late
// or duplicate ACK must never settle a durable final.
func (g requestGate) consumeAck(f frame) bool {
	id := f.Headers.RequestID
	u := g[id]
	if u.stream == "" {
		return false
	}
	if !u.closed && !u.waitUntil.IsZero() && f.Code != nil && (f.Command == "" || f.Command == respond) {
		u.closed = *f.Code != 0
		u.waitUntil = time.Time{}
		g[id] = u
	}
	return true
}

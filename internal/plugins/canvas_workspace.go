package plugins

import (
	"context"
	"strings"
)

// CanvasWorkspaceFunc resolves a host-selected topic on the endpoint serving the canvas.
// It returns nil if the topic has no workspace or the lookup failed.
type CanvasWorkspaceFunc func(ctx context.Context, topicID string) *CanvasWorkspace

type CanvasWorkspace struct {
	Name   string     `json:"name"`
	Dir    string     `json:"dir"`
	Source string     `json:"source"`
	Git    *CanvasGit `json:"git,omitempty"`
}

type CanvasGit struct {
	Host   string `json:"host"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// A nil embedded context omits both fields. An opted-in standalone page gets "", null.
type CanvasContext struct {
	Session   string           `json:"session"`
	Workspace *CanvasWorkspace `json:"workspace"`
}

func (s *Store) canvasContext(ctx context.Context, p *Plugin, topicID string) *CanvasContext {
	if !p.HasCapability(CapabilityWorkspace) {
		return nil
	}
	out := &CanvasContext{}
	if topicID = strings.TrimSpace(topicID); topicID != "" {
		out.Session = "console:" + topicID
		if s.workspace != nil {
			out.Workspace = s.workspace(ctx, topicID)
		}
	}
	return out
}

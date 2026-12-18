package httpapi

import (
	"context"
	"encoding/json"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

type plainReplyHTTPPreviewKey struct{}

type plainReplyHTTPPreview struct {
	request         *gin.Context
	seq             int
	started, closed bool
}

func (a *aiWorkbenchApplication) plainReplyPreviewEnabled(org string) bool {
	return a != nil && a.plainReplyPreviewTrial && a.plainReplyEnabled(org) && a.plan != nil &&
		a.plan.text != nil && a.plan.text.BaseTransport != nil
}

func (a *aiWorkbenchApplication) plainReplyPreviewRoute(ctx context.Context, org string, frozen *aicapability.ModelProfile) bool {
	if a.plainReplyPreviewEnabled(org) && (frozen == nil || !frozen.RegisteredPlainResponsesProfile()) {
		return true
	}
	if !a.plainReplyEnabled(org) {
		return false
	}
	route, err := a.plan.routes.Resolve(ctx, plainReplyRoute(org))
	return err == nil && route.Profile.RegisteredPlainResponsesProfile() &&
		(frozen == nil || route.Profile == *frozen)
}

func (a *aiWorkbenchApplication) openPlainReplyPreview(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, in aiworkbench.MessageInput) (*plainReplyHTTPPreview, context.Context) {
	values := c.Request.Header.Values("Accept")
	if len(values) != 1 || values[0] != "text/event-stream" || in.PlainReply != aiworkbench.PlainReplyVersion ||
		!in.ValidSelection() || !a.plainReplyPreviewRoute(ctx, scope.OrganizationID, nil) {
		return nil, ctx
	}
	preview := &plainReplyHTTPPreview{request: c}
	return preview, context.WithValue(ctx, plainReplyHTTPPreviewKey{}, preview)
}

func (s *plainReplyHTTPPreview) write(event string, data gin.H) {
	if s.closed || s.request.Request.Context().Err() != nil {
		s.closed = true
		return
	}
	s.seq++
	data["seq"] = s.seq
	raw, err := json.Marshal(data)
	if err != nil || len(raw) > 32*1024 {
		s.closed = true
		return
	}
	w := s.request.Writer
	if !s.started {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "private, no-store, no-transform")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeaderNow()
	}
	s.started = true
	if _, err = w.WriteString("event: " + event + "\ndata: " + string(raw) + "\n\n"); err != nil {
		s.closed = true
		return
	}
	w.Flush()
}

func (s *plainReplyHTTPPreview) outcome() {
	s.write("outcome", gin.H{"code": "OUTCOME_UNKNOWN"})
}

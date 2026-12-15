package httpapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
)

// References are private Chat objects. The client supplies bytes, never
// their storage location, role, content identity or immutable read proof.
type intakeReferences struct {
	Key    string                  `json:"key,omitempty"`
	Images []aiworkbench.ChatImage `json:"images,omitempty"`
}

func intakeReferenceOperation(c workstore.OwnDraftCard, key string) string {
	return aiworkbench.ChatImageOperation(c.Scope, c.Member, c.Conversation, "intake-evidence-v1/"+c.Message+"/"+key)
}

func storeReferences(ctx context.Context, s *ChatImageStorage, c workstore.OwnDraftCard, key string, raw [][]byte) (intakeReferences, error) {
	images, err := inspectChatImages(raw)
	if err != nil || !acquisitionHTTPUUID(key) {
		return intakeReferences{}, aiworkbench.ErrInvalid
	}
	op := intakeReferenceOperation(c, key)
	if err = s.store(ctx, c.Scope.OrganizationID, op, "intake-evidence-v1", images, raw); err != nil {
		return intakeReferences{}, err
	}
	return intakeReferences{key, images}, nil
}

func (r intakeReferences) bytes(ctx context.Context, s *ChatImageStorage, c workstore.OwnDraftCard) ([][]byte, error) {
	if len(r.Images) == 0 && r.Key == "" {
		return nil, nil
	}
	if !acquisitionHTTPUUID(r.Key) || !aiworkbench.ValidChatImageSelection(r.Images) {
		return nil, aiworkbench.ErrInvalid
	}
	op := intakeReferenceOperation(c, r.Key)
	intent := chatImageWriteIntent(c.Scope.OrganizationID, op, "intake-evidence-v1", r.Images)
	res, err := s.Capacity.FindWrite(ctx, intent.OrganizationID, intent.Owner, op)
	if err != nil || res.State != "CLOSED" || res.Intent != intent {
		return nil, aiworkbench.ErrUnavailable
	}
	out := make([][]byte, len(r.Images))
	for i, img := range r.Images {
		data, ok, err := s.read(ctx, op, i, img)
		if err != nil || !ok {
			return nil, aiworkbench.ErrUnavailable
		}
		out[i] = data
	}
	return out, nil
}

type proposalInput struct {
	Notes   string                      `json:"notes"`
	Goal    string                      `json:"goal"`
	Style   string                      `json:"style"`
	Answers string                      `json:"answers"`
	Photos  []collection.OwnIntakeImage `json:"photos"`
}

func (in proposalInput) materials(refs intakeReferences) intake.Materials {
	m := intake.Materials{Notes: in.Notes, Goal: in.Goal, Style: in.Style, Answers: in.Answers}
	for _, p := range in.Photos {
		m.Photos = append(m.Photos, p.Hash)
	}
	for _, p := range refs.Images {
		m.References = append(m.References, p.SHA256)
	}
	return m
}

type proposalWorkingCopy struct {
	Input      proposalInput    `json:"input"`
	References intakeReferences `json:"references"`
	Form       json.RawMessage  `json:"form"`
}

// Re-read the original bytes on analysis and adoption, including under
// retries. The URL is compared to the authorized SourceMedia receipt first.
func (a *aiWorkbenchApplication) proposalPhotos(ctx context.Context, in proposalInput) error {
	for _, p := range in.Photos {
		result, err := a.ownIntake.ReadMedia(ctx, collection.MediaIdentity{Hash: p.Hash, Bytes: p.Bytes})
		if errors.Is(err, collection.ErrUnavailable) {
			return aiworkbench.ErrUnavailable
		}
		if err != nil || result.URL != p.URL || result.Hash != p.Hash || result.Bytes != p.Bytes {
			return aiworkbench.ErrInvalid
		}
	}
	return nil
}

func (a *aiWorkbenchApplication) proposalBytes(ctx context.Context, c workstore.OwnDraftCard, w proposalWorkingCopy) ([][]byte, error) {
	n := len(w.Input.Photos)
	if n == 0 || n+len(w.References.Images) > aicapability.MaximumChatImages || !w.Input.materials(w.References).Valid() {
		return nil, aiworkbench.ErrInvalid
	}
	if err := a.proposalPhotos(ctx, w.Input); err != nil {
		return nil, err
	}
	var group [][]byte
	for _, p := range w.Input.Photos {
		b, found, err := a.proposals.read(ctx, p.URL, aicapability.MaximumSingleImageBytes)
		if err != nil || !found || int64(len(b)) != p.Bytes || intakeDigest(b) != p.Hash {
			return nil, aiworkbench.ErrInvalid
		}
		group = append(group, b)
	}
	private, err := w.References.bytes(ctx, a.proposals.private, c)
	if err != nil {
		return nil, err
	}
	group = append(group, private...)
	if _, err := inspectChatImages(group); err != nil {
		return nil, err
	}
	return group, nil
}

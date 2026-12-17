//go:build podformaloffline

package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

// PODOfflineTransport is an opt-in fake-only bridge. Each client must have an
// injected transport; no defaults, credentials, or assembly are supplied.
type PODOfflineTransport struct {
	protocol                podDraftProtocol
	binding                 podDraftBinding
	token, filename         string
	upload, originals       *http.Client
	proof                   DraftMediaFingerprint
	draft                   Draft
	target                  *stagedImageTarget
	uploaded, ticketStarted bool
}

func NewPODOfflineTransport(admin, upload, originals http.RoundTripper, i Installation, definition, token string, d Draft, size int64, sha string) (*PODOfflineTransport, error) {
	hash, err := hex.DecodeString(sha)
	if admin == nil || upload == nil || originals == nil || err != nil || len(hash) != 32 || size < 1 || size > MaxStagedDraftImageBytes || len(d.Images) != 0 || d.SourceKey != "" {
		return nil, ErrInvalidRequest
	}
	d.Images = nil
	return &PODOfflineTransport{
		protocol: newPODDraftProtocol(&http.Client{Transport: admin}),
		binding:  podDraftBinding{installation: i, definitionID: definition}, token: token, filename: uuid.NewString() + ".png",
		upload: boundedClient(&http.Client{Transport: upload}), originals: boundedClient(&http.Client{Transport: originals}),
		proof: DraftMediaFingerprint{Size: size, Hash: [32]byte(hash)}, draft: d,
	}, nil
}

func (*PODOfflineTransport) String() string   { return "POD offline transport [redacted]" }
func (*PODOfflineTransport) GoString() string { return "POD offline transport [redacted]" }

func (p *PODOfflineTransport) Ticket(ctx context.Context, opaque PODOpaqueID, fresh func() error) error {
	if p.ticketStarted || opaque == (PODOpaqueID{}) || fresh == nil {
		return ErrDraftOutcomeUnknown
	}
	if err := p.protocol.checkBinding(ctx, p.binding, p.token, true); err != nil {
		return err
	}
	if err := fresh(); err != nil {
		return ErrDraftUnverified
	}
	p.ticketStarted = true
	p.binding.opaqueID = opaque
	var data struct {
		Result *struct {
			Targets []stagedImageTarget `json:"stagedTargets"`
			Errors  *[]json.RawMessage  `json:"userErrors"`
		} `json:"stagedUploadsCreate"`
	}
	vars := map[string][]stagedImageInput{"input": {{Filename: p.filename, MIMEType: stagedPNGMIMEType, Method: "POST", Resource: "IMAGE"}}}
	err := p.protocol.sendOneMutation(ctx, p.binding.installation.Domain, p.token, stagedUploadsQuery, vars, &data)
	if err != nil || data.Result == nil || data.Result.Errors == nil || len(*data.Result.Errors) != 0 || len(data.Result.Targets) != 1 {
		return ErrDraftOutcomeUnknown
	}
	t := data.Result.Targets[0]
	if !t.valid(p.filename, stagedPNGMIMEType) {
		return ErrDraftUnverified
	}
	for _, param := range t.Parameters {
		if param.Name == "acl" && param.Value == "private" {
			p.target = &t
			return nil
		}
	}
	return ErrDraftUnverified
}

func (p *PODOfflineTransport) Bytes(ctx context.Context, content []byte) error {
	if p.target == nil || p.uploaded || int64(len(content)) != p.proof.Size || sha256.Sum256(content) != p.proof.Hash ||
		http.DetectContentType(content) != stagedPNGMIMEType {
		return ErrDraftUnverified
	}
	// Discard this in-process ticket before upload, including on unknown reply.
	target := *p.target
	p.target = nil
	if err := p.protocol.checkBinding(ctx, p.binding, p.token, true); err != nil {
		return err
	}
	if err := target.upload(ctx, p.upload, p.filename, stagedPNGMIMEType, content); err != nil {
		return ErrDraftOutcomeUnknown
	}
	p.uploaded = true
	p.draft.Images = []DraftImage{{URL: target.ResourceURL}}
	return nil
}

func (p *PODOfflineTransport) Create(ctx context.Context) (string, error) {
	if !p.uploaded {
		return "", ErrDraftUnverified
	}
	p.uploaded = false
	return p.protocol.createDraft(ctx, p.binding, p.token, p.draft)
}

type PODOfflineObservation struct {
	ProductID, MediaID string
	OpaqueID           PODOpaqueID
	VerifiedImage      DraftMediaFingerprint
}

func (p *PODOfflineTransport) Read(ctx context.Context, opaque PODOpaqueID, ack string) (PODOfflineObservation, error) {
	if opaque == (PODOpaqueID{}) {
		return PODOfflineObservation{}, ErrDraftUnverified
	}
	b := p.binding
	b.opaqueID = opaque
	e, err := p.protocol.readOriginal(ctx, b, p.token, ack)
	if err != nil || e.productID == "" {
		return PODOfflineObservation{}, err
	}
	out := PODOfflineObservation{ProductID: e.productID, MediaID: e.mediaID, OpaqueID: opaque}
	// Preflight and lost ACK observations never confirm approval/settlement.
	if ack == "" {
		return out, nil
	}
	if err := e.verifyOriginalMedia(ctx, p.originals, p.proof); err != nil {
		return out, err
	}
	out.VerifiedImage = p.proof
	return out, nil
}

func (p *PODOfflineTransport) Preflight(ctx context.Context) error {
	return p.protocol.checkBinding(ctx, p.binding, p.token, true)
}

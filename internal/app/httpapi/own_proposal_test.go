package httpapi

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
	"github.com/stretchr/testify/require"
)

type intakeMissingClose struct {
	storagecapacity.WriteAdmissionRecorder
}

func (intakeMissingClose) CloseWrite(context.Context, string, string, storagecapacity.CloseProof) error {
	return storagecapacity.ErrUnknown
}

type intakeMissingConfirmation struct {
	storagecapacity.WriteAdmissionRecorder
}

func (intakeMissingConfirmation) ConfirmStored(context.Context, string, string, string, string, string, int64) error {
	return storagecapacity.ErrUnknown
}
func TestIntakeRequiresCapacityCompletion(t *testing.T) {
	for _, step := range []string{"confirm", "close"} {
		t.Run(step, func(t *testing.T) { testIntakeCompletion(t, step) })
	}
}
func testIntakeCompletion(t *testing.T, step string) {
	ctx := context.Background()
	card := workstore.OwnDraftCard{Scope: aiworkbench.Scope{OrganizationID: "org", ActorID: "writer"}, Member: "member", Conversation: uuid.NewString(), Message: uuid.NewString()}
	id := uuid.NewString()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	files := [][]byte{b.Bytes()}
	images, err := inspectChatImages(files)
	require.NoError(t, err)
	refs := intakeReferences{id, images}
	objects := &interruptedChatImageObjects{objects: map[string]s3.ImmutableObjectPut{}, writes: map[string]int{}}
	capacity := chatImageStorageCapacityFixture(t)
	private := &ChatImageStorage{Objects: objects, Capacity: intakeMissingClose{capacity}, Namespace: "test-private"}
	if step == "confirm" {
		private.Capacity = intakeMissingConfirmation{capacity}
	}
	_, err = storeReferences(ctx, private, card, id, files)
	require.Error(t, err)
	require.Len(t, objects.objects, 1)
	_, err = refs.bytes(ctx, private, card)
	require.Error(t, err)
	private.Capacity = capacity
	_, err = storeReferences(ctx, private, card, id, files)
	require.NoError(t, err)
	_, err = refs.bytes(ctx, private, card)
	require.NoError(t, err)
	require.Equal(t, 1, objects.writes[aiworkbench.ChatImageObject(intakeReferenceOperation(card, id), 0)])
}

func TestIntakeReferencesArePrivateScopedAndRecoverable(t *testing.T) {
	c := workstore.OwnDraftCard{Scope: aiworkbench.Scope{OrganizationID: "org", ActorID: "user"}, Member: "member", Conversation: uuid.NewString(), Message: uuid.NewString()}
	key := uuid.NewString()
	ctx := context.Background()
	group := make([][]byte, 2)
	for i := range group {
		var b bytes.Buffer
		require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, i+1, 1))))
		group[i] = b.Bytes()
	}
	op := intakeReferenceOperation(c, key)
	require.NotEqual(t, aiworkbench.ChatImageOperation(c.Scope, c.Member, c.Conversation, key), op)
	objects := &interruptedChatImageObjects{objects: map[string]s3.ImmutableObjectPut{}, writes: map[string]int{}, interrupted: aiworkbench.ChatImageObject(op, 1)}
	private := &ChatImageStorage{Objects: objects, Capacity: chatImageStorageCapacityFixture(t), Namespace: "private-test"}
	_, err := storeReferences(ctx, private, c, key, group)
	require.Error(t, err)
	_, err = storeReferences(ctx, private, c, key, [][]byte{group[1], group[0]})
	require.Error(t, err)
	refs, err := storeReferences(ctx, private, c, key, group)
	require.NoError(t, err)
	require.Len(t, refs.Images, 2)
	require.Equal(t, 1, objects.writes[aiworkbench.ChatImageObject(op, 0)])
	for _, field := range []string{"organization", "actor", "conversation", "member", "message"} {
		f := c
		switch field {
		case "organization":
			f.Scope.OrganizationID = "other"
		case "actor":
			f.Scope.ActorID = "other"
		case "conversation":
			f.Conversation = uuid.NewString()
		case "message":
			f.Message = uuid.NewString()
		case "member":
			f.Member = "other"
		}
		_, err = refs.bytes(ctx, private, f)
		require.Error(t, err)
	}
	content, err := refs.bytes(ctx, private, c)
	require.NoError(t, err)
	require.Equal(t, group, content)
	refs.Images[0] = refs.Images[1]
	_, err = refs.bytes(ctx, private, c)
	require.Error(t, err)
}

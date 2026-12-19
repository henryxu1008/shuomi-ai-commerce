package responsewire

import (
	"encoding/json"
	"fmt"
	"io"
)

// Emits the actual Responses event family (not Chat-completion chunks).
// The older non-stream fixture omits msg.id; the generated STREAM always has it.
func WriteMiniPlainFixtureStream(w io.Writer, complete []byte) error {
	type obj = map[string]any
	var result obj
	if err := json.Unmarshal(complete, &result); err != nil {
		return err
	}
	item := result["output"].([]any)[0].(obj)
	if item["id"] == nil {
		item["id"] = "msg_fixture"
	}
	part := item["content"].([]any)[0].(obj)
	response := obj{"id": result["id"], "object": "response", "status": "in_progress", "model": result["model"], "output": []any{}, "service_tier": "default"}
	start := obj{"id": item["id"], "type": "message", "role": "assistant", "status": "in_progress", "content": []any{}}
	seq := 0
	emit := func(name string, v obj) error {
		v["type"] = name
		v["sequence_number"] = seq
		seq++
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		return err
	}
	coords := func() obj { return obj{"output_index": 0, "content_index": 0, "item_id": item["id"]} }
	frames := []struct {
		name  string
		event obj
	}{{"response.created", obj{"response": response}}, {"response.in_progress", obj{"response": response}}, {"response.output_item.added", obj{"output_index": 0, "item": start}}}
	v := coords()
	v["part"] = obj{"type": "output_text", "text": "", "annotations": []any{}}
	frames = append(frames, struct {
		name  string
		event obj
	}{"response.content_part.added", v})
	for _, f := range frames {
		if err := emit(f.name, f.event); err != nil {
			return err
		}
	}
	text, _ := part["text"].(string)
	split := 0
	for n := range text {
		if n >= len(text)/2 {
			split = n
			break
		}
	}
	for _, s := range []string{text[:split], text[split:]} {
		v := coords()
		v["delta"] = s
		v["logprobs"] = []any{}
		if err := emit("response.output_text.delta", v); err != nil {
			return err
		}
	}
	v = coords()
	v["text"] = text
	v["logprobs"] = []any{}
	if err := emit("response.output_text.done", v); err != nil {
		return err
	}
	v = coords()
	v["part"] = part
	if err := emit("response.content_part.done", v); err != nil {
		return err
	}
	if err := emit("response.output_item.done", obj{"output_index": 0, "item": item}); err != nil {
		return err
	}
	return emit("response.completed", obj{"response": result})
}

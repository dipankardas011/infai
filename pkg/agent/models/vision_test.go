package models

import (
	"encoding/json"
	"testing"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
)

var testImage = contracts.ImageInput{
	Name:      "clipboard-1.png",
	MediaType: "image/png",
	Data:      []byte("png-bytes"),
	Width:     4,
	Height:    3,
}

const testImageDataURL = "data:image/png;base64,cG5nLWJ5dGVz"

var testImageModel = contracts.LLMModelConfiguration{
	Id:            "test-model",
	InputModality: []contracts.LLMSupportedModality{contracts.ModalityText, contracts.ModalityImage},
}

func TestGenericOpenAIWireMessageImageJSON(t *testing.T) {
	messages := openAIWireMessages(testImageModel, []contracts.ChatMessage{
		contracts.NewUserMessageWithInput(contracts.UserInput{Text: "Describe this", Images: []contracts.ImageInput{testImage}}),
	})
	raw, err := json.Marshal(messages[0])
	if err != nil {
		t.Fatal(err)
	}
	want := `{"role":"user","content":[{"type":"text","text":"Describe this"},{"type":"image_url","image_url":{"url":"` + testImageDataURL + `"}}]}`
	if string(raw) != want {
		t.Fatalf("generic openai request message:\n got: %s\nwant: %s", raw, want)
	}
}

func TestGenericOpenAITextOnlyKeepsStringContent(t *testing.T) {
	messages := openAIWireMessages(testImageModel, []contracts.ChatMessage{contracts.NewUserMessage("hello")})
	raw, err := json.Marshal(messages[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"role":"user","content":"hello"}` {
		t.Fatalf("text-only content changed: %s", raw)
	}
}

func TestDeepSeekWireMessageImageJSON(t *testing.T) {
	messages := deepSeekWireMessages(testImageModel, []contracts.ChatMessage{
		contracts.NewUserMessageWithInput(contracts.UserInput{Text: "Describe this", Images: []contracts.ImageInput{testImage}}),
	})
	raw, err := json.Marshal(messages[0])
	if err != nil {
		t.Fatal(err)
	}
	want := `{"role":"user","content":[{"type":"text","text":"Describe this"},{"type":"image_url","image_url":{"url":"` + testImageDataURL + `"}}]}`
	if string(raw) != want {
		t.Fatalf("deepseek request message:\n got: %s\nwant: %s", raw, want)
	}
}

func TestDeepSeekWireToolImageJSON(t *testing.T) {
	assistant := contracts.ChatMessage{Role: "assistant", ToolCalls: []contracts.ToolCall{{ID: "call-screenshot"}, {ID: "call-text"}}}
	screenshot := contracts.NewToolMessageWithImages("call-screenshot", "Visible viewport", contracts.ToolExecutionSuccess, []contracts.ImageInput{testImage})
	text := contracts.NewToolMessage("call-text", "Page title", contracts.ToolExecutionSuccess)
	for _, tc := range []struct {
		name  string
		model contracts.LLMModelConfiguration
		want  string
	}{
		{
			name:  "vision",
			model: testImageModel,
			want:  `{"role":"tool","content":[{"type":"text","text":"Visible viewport"},{"type":"image_url","image_url":{"url":"` + testImageDataURL + `"}}],"tool_call_id":"call-screenshot"}`,
		},
		{
			name:  "text only",
			model: textOnlyModel("test-model"),
			want:  `{"role":"tool","content":"Visible viewport","tool_call_id":"call-screenshot"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			messages := deepSeekWireMessages(tc.model, []contracts.ChatMessage{assistant, screenshot, text})
			if len(messages) != 3 {
				t.Fatalf("got %d wire messages, want assistant call followed by exactly two tool replies", len(messages))
			}
			for i, want := range []string{tc.want, `{"role":"tool","content":"Page title","tool_call_id":"call-text"}`} {
				raw, err := json.Marshal(messages[i+1])
				if err != nil {
					t.Fatal(err)
				}
				if string(raw) != want {
					t.Fatalf("tool reply %d:\n got: %s\nwant: %s", i+1, raw, want)
				}
			}
		})
	}
}

func TestCodexInputImageJSON(t *testing.T) {
	instructions, input, err := codexInput(testImageModel, []contracts.ChatMessage{
		contracts.NewUserMessageWithInput(contracts.UserInput{Text: "Describe this", Images: []contracts.ImageInput{testImage}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if instructions != "" {
		t.Fatalf("unexpected instructions: %q", instructions)
	}
	if len(input) != 1 {
		t.Fatalf("input items=%d want 1", len(input))
	}
	raw, err := json.Marshal(input[0])
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Type    string          `json:"type"`
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Type != "message" || decoded.Role != "user" {
		t.Fatalf("codex item type/role=%q/%q", decoded.Type, decoded.Role)
	}
	wantContent := `[{"type":"input_text","text":"Describe this"},{"type":"input_image","image_url":"` + testImageDataURL + `"}]`
	if string(decoded.Content) != wantContent {
		t.Fatalf("codex content:\n got: %s\nwant: %s", decoded.Content, wantContent)
	}
}

func TestCodexInputImageOnlyOmitsTextPart(t *testing.T) {
	_, input, err := codexInput(testImageModel, []contracts.ChatMessage{
		contracts.NewUserMessageWithInput(contracts.UserInput{Images: []contracts.ImageInput{testImage}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(input[0])
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	wantContent := `[{"type":"input_image","image_url":"` + testImageDataURL + `"}]`
	if string(decoded.Content) != wantContent {
		t.Fatalf("codex image-only content:\n got: %s\nwant: %s", decoded.Content, wantContent)
	}
}

func TestChatCompletionsImageOnlyContent(t *testing.T) {
	messages := openAIWireMessages(testImageModel, []contracts.ChatMessage{
		contracts.NewUserMessageWithInput(contracts.UserInput{Images: []contracts.ImageInput{testImage}}),
	})
	raw, err := json.Marshal(messages[0])
	if err != nil {
		t.Fatal(err)
	}
	want := `{"role":"user","content":[{"type":"image_url","image_url":{"url":"` + testImageDataURL + `"}}]}`
	if string(raw) != want {
		t.Fatalf("image-only content:\n got: %s\nwant: %s", raw, want)
	}
}

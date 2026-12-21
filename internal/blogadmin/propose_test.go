package blogadmin

import (
	"context"
	"testing"

	"github.com/MALTOisHERE/huginn/internal/llm"
)

type fakeProvider struct {
	text string
	err  error
}

func (f *fakeProvider) Complete(ctx context.Context, system, user string) (llm.Response, error) {
	if f.err != nil {
		return llm.Response{}, f.err
	}
	return llm.Response{Text: f.text, InputTokens: 10, OutputTokens: 5}, nil
}

func TestParseActionsEmptyArray(t *testing.T) {
	actions, err := parseActions("```json\n[]\n```")
	if err != nil {
		t.Fatalf("parseActions() error = %v", err)
	}
	if len(actions) != 0 {
		t.Fatalf("expected no actions, got %+v", actions)
	}
}

func TestParseActionsOneAction(t *testing.T) {
	text := "```json\n[{\"type\": \"set_post_categories\", \"slug\": \"my-post\", \"categories\": [\"News\"]}]\n```"
	actions, err := parseActions(text)
	if err != nil {
		t.Fatalf("parseActions() error = %v", err)
	}
	if len(actions) != 1 || actions[0].Type != "set_post_categories" || actions[0].Slug != "my-post" {
		t.Fatalf("unexpected actions: %+v", actions)
	}
}

func TestParseActionsNoFenceIsAnError(t *testing.T) {
	if _, err := parseActions("I decided not to do anything this week."); err == nil {
		t.Fatal("expected an error when there's no fenced block at all")
	}
}

func TestProposeActionsFailsSoftOnMalformedResponse(t *testing.T) {
	provider := &fakeProvider{text: "not valid at all, no fences here"}
	actions, _, err := ProposeActions(context.Background(), provider, BlogState{}, "summary")
	if err != nil {
		t.Fatalf("expected a malformed response to fail soft (nil error), got: %v", err)
	}
	if len(actions) != 0 {
		t.Fatalf("expected no actions on a malformed response, got %+v", actions)
	}
}

func TestProposeActionsReturnsParsedActions(t *testing.T) {
	provider := &fakeProvider{text: "```json\n[{\"type\": \"rename_category\", \"old_category\": \"A\", \"new_category\": \"B\"}]\n```"}
	actions, resp, err := ProposeActions(context.Background(), provider, BlogState{}, "summary")
	if err != nil {
		t.Fatalf("ProposeActions() error = %v", err)
	}
	if len(actions) != 1 || actions[0].Type != "rename_category" {
		t.Fatalf("unexpected actions: %+v", actions)
	}
	if resp.InputTokens != 10 || resp.OutputTokens != 5 {
		t.Fatalf("expected usage to be passed through, got %+v", resp)
	}
}

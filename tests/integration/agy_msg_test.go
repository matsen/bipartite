package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// rootPayload is a PreInvocation payload for a session's own conversation.
const rootPayload = `{"conversationId":"c1","rootConversationId":"c1"}`

// runAgyLib runs skills/lib/<script> with args and stdin, BIP_AGY_INBOX set to
// inbox and BIP_AGY_NAME set to name (unset when name is empty), and returns
// stdout.
func runAgyLib(t *testing.T, script, inbox, name, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command(filepath.Join(moduleRoot(t), "skills", "lib", script), args...)
	env := []string{"BIP_AGY_INBOX=" + inbox}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "BIP_AGY_") {
			env = append(env, kv)
		}
	}
	if name != "" {
		env = append(env, "BIP_AGY_NAME="+name)
	}
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %v failed: %v\nOutput: %s", script, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// hookMessages parses agy-inbox-hook output into its system messages.
func hookMessages(t *testing.T, out string) []string {
	t.Helper()
	var res struct {
		InjectSteps []struct {
			SystemMessage struct {
				SystemMessage string `json:"systemMessage"`
			} `json:"systemMessage"`
		} `json:"injectSteps"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("hook output is not JSON: %v\n%s", err, out)
	}
	var msgs []string
	for _, s := range res.InjectSteps {
		msgs = append(msgs, s.SystemMessage.SystemMessage)
	}
	return msgs
}

// drain runs the hook for name with a root-conversation payload.
func drain(t *testing.T, inbox, name string) string {
	t.Helper()
	return runAgyLib(t, "agy-inbox-hook", inbox, name, rootPayload)
}

// send runs agy-msg as from.
func send(t *testing.T, inbox, from string, args ...string) {
	t.Helper()
	runAgyLib(t, "agy-msg", inbox, from, "", args...)
}

// TestAgyMsgDeliversThroughHook checks the round trip: agy-msg queues for a
// name with no running session, and that session's hook delivers each message
// once, in order, as a system message naming the sender.
func TestAgyMsgDeliversThroughHook(t *testing.T) {
	inbox := t.TempDir()
	to := "agy-msg-test-recipient"

	if out := drain(t, inbox, to); out != "{}" {
		t.Fatalf("hook with no inbox: got %q, want {}", out)
	}

	send(t, inbox, "pear", to, "first", "message")
	send(t, inbox, "pear", to, `it's "second"`)

	// Another session's hook must not take them.
	if out := drain(t, inbox, "someone-else"); out != "{}" {
		t.Fatalf("another session's hook: got %q, want {}", out)
	}
	if out := drain(t, inbox, ""); out != "{}" {
		t.Fatalf("hook without BIP_AGY_NAME: got %q, want {}", out)
	}

	msgs := hookMessages(t, drain(t, inbox, to))
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2: %q", len(msgs), msgs)
	}
	for i, want := range []string{"first message", `it's "second"`} {
		if !strings.HasPrefix(msgs[i], "Message from agy session pear ") || !strings.HasSuffix(msgs[i], ": "+want) {
			t.Errorf("message %d = %q, want sender pear and text %q", i, msgs[i], want)
		}
	}

	if out := drain(t, inbox, to); out != "{}" {
		t.Fatalf("second drain: got %q, want {}", out)
	}
	left, err := filepath.Glob(filepath.Join(inbox, to, "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("inbox not empty after drain: %v", left)
	}
}

// TestAgyInboxHookSkipsSubagents checks that a subagent, which inherits the
// session's BIP_AGY_NAME, leaves the session's messages in the inbox.
func TestAgyInboxHookSkipsSubagents(t *testing.T) {
	inbox := t.TempDir()
	send(t, inbox, "pear", "plum", "hello")
	sub := `{"conversationId":"child","rootConversationId":"c1"}`
	if out := runAgyLib(t, "agy-inbox-hook", inbox, "plum", sub); out != "{}" {
		t.Fatalf("subagent hook: got %q, want {}", out)
	}
	if msgs := hookMessages(t, drain(t, inbox, "plum")); len(msgs) != 1 {
		t.Fatalf("root hook: got %q, want one message", msgs)
	}
}

// TestAgyInboxHookSetsAsideBadFile checks that a file that is not a JSON string
// is set aside as .bad and does not stop the good messages.
func TestAgyInboxHookSetsAsideBadFile(t *testing.T) {
	inbox := t.TempDir()
	send(t, inbox, "pear", "plum", "good")
	bad := filepath.Join(inbox, "plum", "0.msg")
	if err := os.WriteFile(bad, []byte("not json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs := hookMessages(t, drain(t, inbox, "plum"))
	if len(msgs) != 1 || !strings.HasSuffix(msgs[0], ": good") {
		t.Fatalf("got %q, want the one good message", msgs)
	}
	if _, err := os.Stat(bad + ".bad"); err != nil {
		t.Fatalf("bad file not set aside: %v", err)
	}
}

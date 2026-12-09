package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runAgyLib runs skills/lib/<script> with args, BIP_AGY_INBOX set to inbox and
// BIP_AGY_NAME set to name (unset when name is empty), and returns stdout.
func runAgyLib(t *testing.T, script, inbox, name string, args ...string) string {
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
	cmd.Stdin = strings.NewReader(`{"hookEventName":"PreInvocation"}`)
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

// TestAgyMsgDeliversThroughHook checks the round trip: agy-msg queues for a
// name with no running session, and that session's hook delivers each message
// once, in order, as a system message naming the sender.
func TestAgyMsgDeliversThroughHook(t *testing.T) {
	inbox := t.TempDir()
	to := "agy-msg-test-recipient"

	if out := runAgyLib(t, "agy-inbox-hook", inbox, to); out != "{}" {
		t.Fatalf("hook with no inbox: got %q, want {}", out)
	}

	runAgyLib(t, "agy-msg", inbox, "pear", to, "first", "message")
	runAgyLib(t, "agy-msg", inbox, "pear", to, `it's "second"`)

	// Another session's hook must not take them.
	if out := runAgyLib(t, "agy-inbox-hook", inbox, "someone-else"); out != "{}" {
		t.Fatalf("another session's hook: got %q, want {}", out)
	}
	if out := runAgyLib(t, "agy-inbox-hook", inbox, ""); out != "{}" {
		t.Fatalf("hook without BIP_AGY_NAME: got %q, want {}", out)
	}

	msgs := hookMessages(t, runAgyLib(t, "agy-inbox-hook", inbox, to))
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2: %q", len(msgs), msgs)
	}
	for i, want := range []string{"first message", `it's "second"`} {
		if !strings.HasPrefix(msgs[i], "Message from agy session pear ") || !strings.HasSuffix(msgs[i], ": "+want) {
			t.Errorf("message %d = %q, want sender pear and text %q", i, msgs[i], want)
		}
	}

	if out := runAgyLib(t, "agy-inbox-hook", inbox, to); out != "{}" {
		t.Fatalf("second drain: got %q, want {}", out)
	}
	left, _ := filepath.Glob(filepath.Join(inbox, to, "*"))
	if len(left) != 0 {
		t.Fatalf("inbox not empty after drain: %v", left)
	}
}

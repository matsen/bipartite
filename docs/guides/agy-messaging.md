# agy messaging

`skills/lib/agy-msg` sends a message from one agy session to another. Use it, not agy's `send_message` tool, between sessions that were started separately. `send_message` to a live session forks that session's conversation: the sender's process loads it from disk and runs the reply turn itself, and the recipient's own process never sees it (#598).

## Setup

1. Start each agy session with a name that is unique on the host:

    ```sh
    BIP_AGY_NAME=pear agy
    ```

2. Add the inbox hook to `~/.gemini/config/hooks.json` once per host. It does nothing in a session without `BIP_AGY_NAME`.

    ```json
    {
      "bip-agy-inbox": {
        "PreInvocation": [
          {"type": "command", "command": "~/re/bipartite/skills/lib/agy-inbox-hook"}
        ]
      }
    }
    ```

## Sending

```sh
agy-msg <to> <text...>
```

The message is queued as a file in `~/.local/state/bip/agy-inbox/<to>/` (set `BIP_AGY_INBOX` to move it). The hook runs before each of the recipient's model calls. It delivers each queued message as a system message, which agy marks as not sent by the user. A busy recipient therefore reads it at its next model call.

An idle recipient needs a turn to start. `agy-msg` types the fixed string `check inbox` into its tmux pane, and never the message itself: text typed into a pane reads as the user's own turn. It types only when agy is the pane's foreground program and the footer shows `? for shortcuts`. If the recipient is busy, a background waiter types `check inbox` when it goes idle, but only if the message is still unread. The waiter gives up after 30 minutes.

`agy-msg` finds the recipient's pane by reading `BIP_AGY_NAME` and `TMUX_PANE` from the environment of each running `agy` process. If no process has the name, the message waits in the inbox. If two processes have the name, `agy-msg` wakes neither and exits 1.

## Limits

- A user-said check for agy must skip the turn `check inbox`: it is typed, so agy records it as user input.
- A hook that crashes between claiming and deleting a message leaves a `*.msg.claimed.<pid>` file, which is never delivered. A queued file that is not a JSON string is renamed to `*.msg.bad` and not delivered.
- Subagents run in the session's process and inherit `BIP_AGY_NAME`. The hook delivers only in the session's own conversation, where the payload's `conversationId` equals its `rootConversationId`.

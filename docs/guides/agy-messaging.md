# agy messaging

`skills/lib/agy-msg` sends a message to an agy session, from an agy session or a Claude Code session, and from an agy session to a Claude Code session. Claude-to-Claude messages keep using Claude Code's own `SendMessage`.

Use it, not agy's `send_message` tool, between agy sessions that were started separately. `send_message` to a live session forks that session's conversation: the sender's process loads it from disk and runs the reply turn itself, and the recipient's own process never sees it (#598).

## Setup

1. Give each agy session a name that is unique on the host. Either launch it with the name, or have the session name itself at any time, which needs no restart:

    ```sh
    BIP_AGY_NAME=pear agy
    ~/re/bipartite/skills/lib/agy-msg --name pear   # run by the agy session
    ```

    A send with `BIP_AGY_NAME=<name>` on the command also names an unnamed session. `--name` refuses a name that another live session has, and a session keeps its first name. The name file lives in `<inbox root>/.names/`, keyed by the boot and the agy process's pid and start time, so the name ends with the process.

2. Add the inbox hook to `~/.gemini/config/hooks.json` once per host. It does nothing in an agy session that has no name.

    ```json
    {
      "bip-agy-inbox": {
        "PreInvocation": [
          {"type": "command", "command": "~/re/bipartite/skills/lib/agy-inbox-hook"}
        ]
      }
    }
    ```

3. For agy-to-Claude messages, add the same hook to `~/.claude/settings.json` as a `UserPromptSubmit` hook and as a `PostToolUse` hook with matcher `""`. It exits at once when no message is queued for anyone. A Claude session's name is the one `ListAgents` shows, from `~/.claude/sessions/<pid>.json`.

## Sending

```sh
agy-msg [@]<to> <text...>
```

The sender is the agy session's name, or else the Claude session whose `CLAUDE_CODE_MESSAGING_SOCKET` the command inherited. The message is queued as a file in `~/.local/state/bip/agy-inbox/<to>/` (set `BIP_AGY_INBOX` to move it). It reads "Message from @<from> (reply with `<path to agy-msg> @<from> <text>` if it asks for one): <text>".

The hook delivers each queued message as context. An agy session gets it as a system message before its next model call, which agy marks as not sent by the user. A Claude session gets it as `additionalContext` after its next tool call, or with its next prompt. A busy recipient therefore reads it mid-turn.

An idle recipient needs a turn to start. `agy-msg` types the fixed string `check inbox` into its tmux pane, and never the message itself: text typed into a pane reads as the user's own turn. It types only when the recipient is the pane's foreground program and is idle. For agy, idle means the footer shows `? for shortcuts`. For Claude, it means the registry status is `idle`, or `shell` (at the prompt, with a background shell still open), and no permission prompt is on screen. If the recipient is busy, a waiter started with `tmux run-shell -b` types `check inbox` when it goes idle, but only if the message is still unread. The waiter gives up after 30 minutes.

`agy-msg` finds an agy recipient by the name of each running `agy` process, from its environment or its name file, and finds its pane from `TMUX_PANE`. It finds a Claude recipient by name in `~/.claude/sessions`. It counts every live session with the name, including one with no tmux pane, since each one's hook would drain the inbox. An interactive session can park a live bg job of the same name. `agy-msg` counts the two as one session. It reads the status from the job, which runs the conversation, and wakes the session in the interactive pane. If two sessions have the name, `agy-msg` sends nothing and exits 1. If none has it, the message waits in the inbox. The hook renames a message that is still unread after a day to `*.msg.expired`.

## Limits

- A user-said check must skip the turn `check inbox`: it is typed, so it is recorded as user input.
- A hook that crashes between claiming and deleting a message leaves a `*.msg.claimed.<pid>` file, which is never delivered. A queued file that is not a JSON string is renamed to `*.msg.bad` and not delivered.
- Subagents run in the session's process and inherit its name. The agy hook delivers only where the payload's `conversationId` equals its `rootConversationId`, and the Claude hook only when its input has no `agent_id`.

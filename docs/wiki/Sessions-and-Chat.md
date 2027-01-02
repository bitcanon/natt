# Simultaneous sessions

The SSH server allows four interactive sessions by default. An administrator
can change the limit from 1 to 64 and save it:

```text
NATT# configure terminal
NATT(config)# ssh max-sessions 8
NATT(config)*# end
NATT*# write memory
```

`no ssh max-sessions` restores the default of four. Changes apply immediately
to new sessions; lowering the limit does not disconnect existing sessions.
`show version` reports active sessions and the limit.

Users may open the same project and edit different tasks at the same time.
Opening a task reserves its edit lock until the session leaves it or
disconnects. A task already being edited can be viewed but not changed; leave
and reopen it after the editor releases the lock before making changes.
Project properties are locked on the first successful edit, not on entry, and
the lock is released when leaving the project, opening a task from project
work mode, or disconnecting. Deleting or renaming resources also respects
these locks. Opening a resource already in use shows a notification. The
live status line alongside the prompt shows the current user, connection type,
task being edited, collaborators, and any edit lock; the command prompt shows
the current context.
Collaborators' SSH session labels distinguish simultaneous sessions, including
multiple sessions by the same user. A task opened while
someone else holds its lock shows who holds the lock. SSH labels are
assigned per server run. On narrow terminals, the status line prioritizes the
lock holder and the input scrolls horizontally as needed.

Reloading or replacing running or startup configuration from flash is blocked
while another interactive session is active, including at confirmation time.
Saving the current running configuration remains available.


# Chat

Use `chat users` to list online sessions and `chat <user> <message>` to
message an online user:

```text
NATT# chat anna "Can you check task 9?"
Message sent to anna.
```

Use `chat <user>` without a message to enter chat mode. Each line is sent to
that user; type `exit` to return to the previous context. Entering chat mode
requires the recipient to be online, and an unsent line remains in the input
if delivery fails. To open chat with a user literally named `users`, use
`chat "users"`.

Use `chat mute <user>` to block messages from a user and `chat unmute <user>`
to allow them again. A mute applies to all of your sessions, including new
ones, until you unmute the user or the server restarts. The sender is notified
when a message is blocked; the notice appears red on color-capable terminals.
Exit chat mode before managing mutes. To send a one-off message to a user
literally named `mute` or `unmute`, quote their name, for example
`chat "mute" hello`.

Messages go to all of the recipient's active sessions. They are not stored for
offline users; if a recipient is offline or a session's message queue is full,
the sender receives an error and no session receives that message. You cannot
chat with your own account, even from another session. Incoming messages
appear above the prompt without changing the current input. Delivery
is deferred while paging or clearing the screen, and messages still queued when
a session disconnects are discarded. Any signed-in user can chat.
Incoming messages show the time sent in the server's local time zone, for example
`[16:42] mikael# hello`. If the sender has multiple sessions, the session label
appears after their name.



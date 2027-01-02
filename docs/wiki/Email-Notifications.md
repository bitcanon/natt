# E-mail notifications

While `natt serve` runs, NATT e-mails each user a daily digest of their open
tasks that are due today or overdue. Tasks are included for both their owner
and their assignee, without duplicates when they are the same user. Users with
nothing to report receive no e-mail. The daily briefing lists overdue tasks
first, then tasks due today, grouped by project with priority and due date.

```text
NATT(config)# notify
NATT(config-notify)# enable
NATT(config-notify)# smtp
NATT(config-notify-smtp)# host smtp.example.com
NATT(config-notify-smtp)# port 587
NATT(config-notify-smtp)# security starttls
NATT(config-notify-smtp)# username mailer
NATT(config-notify-smtp)# from natt@example.com
NATT(config-notify-smtp)# from-name "NATT Notification"
NATT(config-notify-smtp)# enable
NATT(config-notify-smtp)# exit
NATT(config-notify)# time 08:00
NATT(config-notify)# timezone Europe/Stockholm
NATT(config-notify)# exit
NATT(config)# user alice
NATT(config-user)# email alice@example.com
NATT(config-user)# notify time 07:30
NATT(config-user)# no notify enable
```

Security is `starttls` (default, port 587), `tls` (implicit TLS, port 465) or
`none` (port 25); `port` in SMTP mode overrides the port. The sender display
name defaults to `NATT Notification`; set `from-name` to override it.

Daily notifications and SMTP delivery are separate switches, both disabled by
default. Use `enable` or `no enable` in the respective configuration mode.
The send time defaults to 08:00 in the server's local zone. A user's
`notify time`, `notify timezone` and `no notify enable` override the shared
settings; `notify enable` and `no notify time|timezone` revert them. The SMTP
password is never stored in the configuration: set it in the
`NATT_SMTP_PASSWORD` environment variable of the server process. Each digest
is sent once per user per local day, even across restarts (state is kept in
`notify_state.json` in the NATT configuration directory), and failed sends are
retried every ten minutes. Existing flat SMTP configurations are migrated
with SMTP enabled.

Use `notify test` in exec mode to send an immediate test email to your own
configured address. Administrators can use `notify test <user>` for any user;
from the local console, the default recipient is the matching NATT user for
the OS username. The command sends the same task digest as the schedule, using
the recipient's effective timezone. If no tasks are due or overdue, it sends
an all-clear email instead. It uses the process's `NATT_SMTP_PASSWORD` and the
running SMTP settings, works even when daily notifications are disabled, and
does not change the digest schedule or sent state. SMTP itself must be enabled,
including for test emails.



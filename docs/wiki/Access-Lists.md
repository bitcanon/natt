# Project access lists

Administrators control which projects other users can reach with access
lists, modeled on Cisco ACLs. A list holds numbered `permit` and `deny`
entries; the first match wins and an implicit `deny project any` ends every
list:

```text
NATT(config)# access-list WEB-TEAM
NATT(config-acl)# remark Web developers
NATT(config-acl)# 10 permit project web
NATT(config-acl)# 20 permit project homelab read-only
NATT(config-acl)# 30 deny project secret
NATT(config-acl)# 40 permit project any read-only
NATT(config-acl)# show
NATT(config-acl)# exit
NATT(config)# user anna
NATT(config-user)# access-group WEB-TEAM
```

`permit` allows viewing and editing tasks; `read-only` allows viewing only.
Without a sequence number, entries are numbered in steps of 10. Remove an
entry with `no <sequence>`. A user can have several access groups, which are
checked in order. Administrators bypass access lists, and the default project
is always accessible. A user without an `access-group` sees no other project
(default deny). `no access-list <name>` is refused while a user still uses it,
and `rename project` updates matching entries. `any` is reserved and cannot be
a project name.

Projects and tasks a user cannot reach are hidden from `show`, `use project`
and completion. Administrators can inspect the result:

```text
NATT# show access-list [<name>]
NATT# show access-list check
NATT# show access-list check anna
NATT# show access-list check anna project web
permit (access list WEB-TEAM, sequence 10)
```

`check` lists the accessible projects for every user; adding a username limits
the summary to that user. The table shows effective read/write or read-only
access and the access-list sequence or built-in rule responsible. Account
privilege can reduce access to read-only; read/write permits task work subject
to ownership and edit locks, while project configuration still requires an
administrator. The `project <name>` form shows the individual ACL decision,
including denials.

Access lists and groups are saved by `write memory` and appear in
`show running-config`.

Access-list displays use the existing theme roles: `config-number` for
sequences, `config-command` for keywords, `project-name` for project
matches, `message-success` for permits, `message-error` for denies, and
`message-warning` for `read-only`. The implicit rule uses
`show-field-name` and `show-field-value` for `implicit` and `any`.



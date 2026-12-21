---
name: third-party-libraries
description: the user is open to adding third-party Go libraries when they help omm8; ask, naming the library and why
metadata:
  type: feedback
---

The user is open to third-party Go libraries when omm8 would benefit from them
(first approved: a pure-Go PDF reader for the manual tool, 2026-12-21).

**Why:** a library that does a job well beats hand-rolled code; the user would
rather weigh it than have it avoided by default.

**How to apply:** propose a library when it clearly helps, naming it, its
license and what it replaces, and wait for a yes before adding it. Keep the
build pure Go (no cgo, see [[omm8-direction]]). Auto mode blocks fetching a
module the user hasn't approved in the conversation.

# Open owner decisions: the world and session plan

Status: open, 2026-12-21. The questions are plan section 12, in the plan's order. The plan calls them
twenty decisions; it lists twenty-one lines, and the last (start order) is a process question rather than a
design choice. Documents 35 to 40 are proposed and nothing in them is built until these are answered.

For each: the question, then the documents that depend on it.

1. Matching: address plus login, then offer to link, or always link by hand? 35, 40.
2. Temp relay worlds: save automatically after a login, or on your choice? 35.
3. Several local worlds linked to one relay record: forbidden, or Duplicate drops the link? (Also the case of
   a relay and desktop on one data folder.) 35, 39, 40.
4. Does the operator see other players' world names, or only owner, address and label? 38.
5. History on disk for multi-user: allowed, and for how long? Data-layer expiry (24 hours, 7 days) and
   checkpoint interval? 36, 37, 39.
6. Seal history with a per-account key so the operator cannot read it, or readable? Readable needs you to
   reverse the platform plan's rule. 37, 39.
7. Allow the relay's service account to upload after a crash (departs from platform decision 10)? 37, 39.
8. Mark the approved web design's "stateless pipe" and "drop the session protocol in the browser" as
   superseded? 36, 37, and the note at the top of 31.
9. World ids in the world file: the `/addworld` switch (the web file already has `-i`) or a `/worldset` line?
   35, 39, 40.
10. Accept `/listworlds` and `/listsockets` temp entries only behind flags? 35.
11. Command names: keep `/assume` and `/release` and rewrite SQUATTER-CONTROL.md, with status in `/relay who`
    and the status line, since `/control` is a TinyFugue builtin? 38, and the notes on 05, 25 and
    wpmu's SQUATTER-CONTROL.md and SWP-GTF.md.
12. Control on attach: automatic, or only when asked, per world? 35, 38.
13. Grace period before control returns to the relay (for example 30 seconds)? 36, 38.
14. May observers type on your own sessions by default? 38.
15. While an admin holds control, may the player `/assume` it back? 38.
16. Require a reason for admin view and control? 38.
17. In notices, name only the relay, or also the admin account? 38.
18. Admin control on a catalog game only when the game's flag allows it? 36, 38.
19. Revocation while the database is down: fail closed or keep serving? 36, 37, 39.
20. Doc 27 reversal ("keyed by the address, not the name") accepted? 35, 40, and the note at the top of 27.
21. Start order: phase 0 now, with the phase 1 documents in parallel? 40.

## Raised while writing, not in the plan's list

- Link compression: a negotiable compression feature for the session protocol on the desktop and wpmu-head links (browsers keep WebSocket permessage-deflate; MCCP is never used past wpmu). Name and wire form proposed, not built. 36.
- Desktop history: add a desktop spool for relay sessions, and give the desktop a way to reach the data layer
  when its relay is gone, or state that desktop resume is relay then nothing. Recommended: the spool. 37.
- Salt the join tag with a per-account secret from the synced home area. 35.
- Where a world that is live on relay A goes when opened direct or via relay B (proposed: attach to A, offer
  "open here instead"). 35.
- Observers on a single-user relay: only roles viewer and operator, no new role; and operator may take
  control (doc 05 allowed admin and local only). 38.
- The ordinal rule for tab identity, and the desktop's routing of `/assume`, `/release`, `/fg` and
  `/listsockets` in a relay tab (proposed in 35 and 38).
- Layout marker file name and the one-release copy-not-move rule for shared folders. 40.
- Web `/admin` view and control: built (buttons beside Kick, reason required, audit shown). Release and leave act first and are audited after (decided). 38.

- Capabilities follow the controller (decided by the owner 2026-12-21, see 38 section 10b). Still to settle: the wording of the notice when capabilities differ, the name and values of the `control_caps` setting.

- History is a rolling window of lines per world, purged when the player completely closes the session (decided by the owner
  2026-12-21, see 37 section 8b). Still to settle: the default N (5000 suggested), the grace period when the GAME closes the
  connection, the orphan backstop (7 days suggested), whether a second socket of one world has its own window, and building it
  (platform line counts per chunk, purge on explicit close, relay spill and uploader trimming by lines) with the cloud work.
- History trimming runs as a scheduled maintenance purge (hourly default, daily option), N is a soft limit (owner 2026-12-21, 37 section 8b). Still to settle: hourly or daily as the default.

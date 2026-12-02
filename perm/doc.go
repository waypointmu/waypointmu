// SPDX-License-Identifier: GPL-3.0-or-later

// Package perm is permissions and grants: principals, capability strings, the policy that
// decides Allow, Deny or Ask, remembered grants, the Automatic/Ask/Never policy for pushed
// Mudlet packages, and the kill switch (docs/design/03-go-client-api.md, perm;
// 06-preferences-security.md).
//
// The Manager is loop-owned: no locks, and time comes from a core.Clock. Prompts are not shown
// here: Request hands the question to an Asker (a head's UI or wpmu's TF prompt line) and the
// Asker answers on the loop.
//
// Grants are keyed by world, package id and the package's signer key (or its hash when
// unsigned), so a new signer or a new unsigned hash starts with no grants. They persist in the
// two formats 06 gives: wpmu's ~/.wpmu/grants.tf (/grant lines, editable) and the WaypointMU
// Client's permissions.json; both carry the same fields.
package perm

// SPDX-License-Identifier: Apache-2.0

package claims

// AskOffText ends AskText: the switch that turns the ask off everywhere, and the one for this session only. The Stop
// hook replaces it at a turn the claim witness will check, where these commands alone do not stop the ask
// (askOffText, internal/recorder/askneeded.go).
const AskOffText = "Off: onedroid claims ask off, or onedroid claims ask off --session for this session only"

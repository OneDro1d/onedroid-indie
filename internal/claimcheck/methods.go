// SPDX-License-Identifier: Apache-2.0

package claimcheck

import "context"

const methodListPath = "/api/witness/methods"

// listName names a public list in the egress log's error.
func listName(path string) string {
	if path == methodListPath {
		return "method list"
	}
	return "price list"
}

// MethodVersion reads the witness's method list (GET /api/witness/methods on the witness's host, no key sent, as the price
// list is read) and gives the version it serves of method id, e.g. "1.14.0" for judge.supports. ok is false when the list
// cannot be read, has no methods list, or does not name id with a string version. The request is in the egress log,
// without a key.
func (c *Client) MethodVersion(ctx context.Context, id string) (string, bool) {
	v, ok := c.publicJSON(ctx, methodListPath)
	if !ok {
		return "", false
	}
	m, _ := v.(map[string]any)
	list, _ := m["methods"].([]any)
	for _, e := range list {
		mm, _ := e.(map[string]any)
		if mm["id"] != id {
			continue
		}
		if s, isStr := mm["version"].(string); isStr && s != "" {
			return s, true
		}
		return "", false
	}
	return "", false
}

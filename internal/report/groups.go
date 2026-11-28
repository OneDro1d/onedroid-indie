package report

// ByCommit totals the counted lines per commit (the commit a line is shown on: a copied line
// counts once, on the oldest). A commit with no lines has no group. Name is the full sha, Label
// the commit's subject line.
func (r Report) ByCommit() []Group {
	by := map[string]*Group{}
	for _, row := range r.Rows {
		g := get(by, row.Commit)
		g.Label = row.Subject
		addRow(g, row)
	}
	return sorted(by)
}

// ByRepo totals the counted lines per repository. Rows with no repository (the default report)
// are grouped under the empty name, so build the report from commits that carry Repo.
func (r Report) ByRepo() []Group {
	by := map[string]*Group{}
	for _, row := range r.Rows {
		addRow(get(by, row.Repo), row)
	}
	return sorted(by)
}

// USD prints a group's list price the way the report does ("<$0.01" for a cost that rounds to
// nothing, "+unpriced" when a model had no price).
func USD(g Group) string { return usd(g) }

func addRow(g *Group, row Row) {
	g.Tokens.Add(row.Tokens)
	g.Lines++
	if row.USD != nil {
		g.USD += *row.USD
	} else {
		g.Unpriced = true
	}
}

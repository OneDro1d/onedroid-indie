// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"
)

const (
	width   = 880
	margin  = 20
	lineH   = 19
	gap     = 10 // between scenes
	columns = 100
	step    = 1.4 // seconds between scenes
)

var colour = map[string]string{"you": "#A1A1AA", "tool": "#D4D4D8", "agent": "#FAFAF9", "indie": "#FAFAF9"}
var label = map[string]string{"you": "you", "tool": "tool", "agent": "agent", "indie": "OneDroid"}

// draw returns the scenes as an SVG that shows them one after the other, once, and then keeps the whole picture. Someone
// who asked for less motion sees the whole picture at once. Text is wrapped, never cut or changed.
func draw(scenes []scene, version string) string {
	var body strings.Builder
	y := 58
	for i, s := range scenes {
		var lines []string
		if s.title != "" {
			lines = append(lines, s.title)
		}
		if s.text != "" {
			lines = append(lines, wrap(s.text, columns)...)
		}
		fmt.Fprintf(&body, "<g class=\"s\" style=\"animation-delay:%.1fs\">\n", float64(i)*step)
		if s.who == "indie" {
			fmt.Fprintf(&body, "<rect x=\"%d\" y=\"%d\" width=\"%d\" height=\"%d\" rx=\"4\" fill=\"#1C1917\"/><rect x=\"%d\" y=\"%d\" width=\"3\" height=\"%d\" fill=\"#E8590C\"/>\n",
				margin-8, y-14, width-2*margin+16, len(lines)*lineH+8, margin-8, y-14, len(lines)*lineH+8)
		}
		fmt.Fprintf(&body, "<text x=\"%d\" y=\"%d\" fill=\"#A1A1AA\">%s</text>\n", margin, y, label[s.who])
		for j, l := range lines {
			fill, weight := colour[s.who], ""
			if s.title != "" && j == 0 {
				weight = " font-weight=\"600\""
				if s.who == "indie" {
					fill = "#FB923C"
				}
			}
			if s.who == "tool" && j == 1 && strings.HasPrefix(l, "exit ") {
				fill = "#4ADE80"
				if l != "exit 0" {
					fill = "#F87171"
				}
			}
			fmt.Fprintf(&body, "<text x=\"%d\" y=\"%d\" fill=\"%s\"%s>%s</text>\n", margin+78, y, fill, weight, html.EscapeString(l))
			y += lineH
		}
		body.WriteString("</g>\n")
		y += gap
		if s.who == "indie" {
			y += gap / 2 // below the box
		}
	}
	height := y + 34
	foot := []string{"A replay. The agent's messages are scripted; each also hands over one claim, which is not drawn.",
		"go test really ran, and every OneDroid line is what " + version + " printed."}
	var b strings.Builder
	fmt.Fprintf(&b, "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 %d %d\" width=\"%d\" height=\"%d\" role=\"img\" font-family=\"ui-monospace,SFMono-Regular,Menlo,Consolas,'DejaVu Sans Mono',monospace\" font-size=\"12.5\">\n", width, height, width, height)
	b.WriteString("<title>An agent claims a failed test run passed; OneDroid Indie sends the claim back, and the next answer is proven</title>\n")
	b.WriteString("<style>text{white-space:pre}.s{animation:in .3s ease-out both}@keyframes in{from{opacity:0}to{opacity:1}}@media (prefers-reduced-motion:reduce){.s{animation:none}}</style>\n")
	fmt.Fprintf(&b, "<rect width=\"%d\" height=\"%d\" rx=\"8\" fill=\"#0A0A0B\"/>\n", width, height)
	fmt.Fprintf(&b, "<text x=\"%d\" y=\"28\" fill=\"#FAFAF9\" font-weight=\"600\">OneDroid Indie checks what the agent says against what it ran</text>\n", margin)
	b.WriteString(body.String())
	for i, l := range foot {
		fmt.Fprintf(&b, "<text x=\"%d\" y=\"%d\" fill=\"#A1A1AA\" font-size=\"11\">%s</text>\n", margin, height-28+i*15, html.EscapeString(l))
	}
	b.WriteString("</svg>\n")
	return b.String()
}

// wrap breaks each line of s at a space so that none is longer than n characters; a wrapped line keeps its indent. Tabs
// become spaces to the next multiple of 8, as a terminal shows them.
func wrap(s string, n int) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimRight(expandTabs(l), " ")
		indent := l[:len(l)-len(strings.TrimLeft(l, " "))]
		for utf8.RuneCountInString(l) > n {
			r := []rune(l)
			cut := n
			for cut > len(indent) && r[cut] != ' ' {
				cut--
			}
			if cut <= len(indent) {
				cut = n
			}
			out = append(out, string(r[:cut]))
			l = indent + strings.TrimLeft(string(r[cut:]), " ")
		}
		out = append(out, l)
	}
	return out
}

func expandTabs(l string) string {
	var b strings.Builder
	col := 0
	for _, r := range l {
		if r != '\t' {
			b.WriteRune(r)
			col++
			continue
		}
		for {
			b.WriteByte(' ')
			if col++; col%8 == 0 {
				break
			}
		}
	}
	return b.String()
}

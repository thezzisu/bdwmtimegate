package codec

import (
	"fmt"
	htmlstd "html"
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// ANSI 8-color palette used by classic BBS terminals and mapped cleanly to/from
// new BBS sanitized HTML colors (`span style="color:...;background-color:..."`).
type rgb struct{ r, g, b int }

var ansiPalette = [8]rgb{
	{0, 0, 0},       // 0 black
	{205, 49, 49},   // 1 red
	{13, 188, 121},  // 2 green
	{229, 229, 16},  // 3 yellow
	{36, 114, 200},  // 4 blue
	{188, 63, 188},  // 5 magenta
	{17, 168, 205},  // 6 cyan
	{229, 229, 229}, // 7 white
}

var ansiHexNormal = [8]string{
	"#000000", "#cc0000", "#008000", "#808000",
	"#0000cc", "#800080", "#008080", "#808080",
}

var ansiHexBright = [8]string{
	"#666666", "#ff0000", "#00cc00", "#cccc00",
	"#3366ff", "#cc00cc", "#00cccc", "#ffffff",
}

var namedCSSColors = map[string]rgb{
	"black":   {0, 0, 0},
	"white":   {255, 255, 255},
	"red":     {220, 38, 38},
	"green":   {22, 163, 74},
	"blue":    {37, 99, 235},
	"yellow":  {234, 179, 8},
	"purple":  {147, 51, 234},
	"orange":  {234, 88, 12},
	"gray":    {128, 128, 128},
	"grey":    {128, 128, 128},
	"teal":    {13, 148, 136},
	"navy":    {0, 0, 128},
	"maroon":  {128, 0, 0},
	"olive":   {128, 128, 0},
	"silver":  {192, 192, 192},
	"aqua":    {0, 255, 255},
	"fuchsia": {255, 0, 255},
}

func parseCSSColor(raw string) (rgb, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if c, ok := namedCSSColors[v]; ok {
		return c, true
	}
	if strings.HasPrefix(v, "#") {
		h := v[1:]
		if len(h) == 3 {
			r, e1 := strconv.ParseInt(string([]byte{h[0], h[0]}), 16, 32)
			g, e2 := strconv.ParseInt(string([]byte{h[1], h[1]}), 16, 32)
			b, e3 := strconv.ParseInt(string([]byte{h[2], h[2]}), 16, 32)
			if e1 == nil && e2 == nil && e3 == nil {
				return rgb{int(r), int(g), int(b)}, true
			}
		} else if len(h) == 6 {
			r, e1 := strconv.ParseInt(h[0:2], 16, 32)
			g, e2 := strconv.ParseInt(h[2:4], 16, 32)
			b, e3 := strconv.ParseInt(h[4:6], 16, 32)
			if e1 == nil && e2 == nil && e3 == nil {
				return rgb{int(r), int(g), int(b)}, true
			}
		}
	}
	if strings.HasPrefix(v, "rgb(") && strings.HasSuffix(v, ")") {
		parts := strings.Split(v[4:len(v)-1], ",")
		if len(parts) == 3 {
			r, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			g, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			b, e3 := strconv.Atoi(strings.TrimSpace(parts[2]))
			if e1 == nil && e2 == nil && e3 == nil {
				return rgb{r, g, b}, true
			}
		}
	}
	return rgb{}, false
}

func nearestANSI(c rgb) (idx int, bright bool) {
	bestDist := math.MaxFloat64
	for i, p := range ansiPalette {
		dr := float64(c.r - p.r)
		dg := float64(c.g - p.g)
		db := float64(c.b - p.b)
		d := dr*dr + dg*dg + db*db
		if d < bestDist {
			bestDist = d
			idx = i
		}
	}
	maxCh := c.r
	if c.g > maxCh {
		maxCh = c.g
	}
	if c.b > maxCh {
		maxCh = c.b
	}
	bright = maxCh >= 220
	return idx, bright
}

type textStyle struct {
	bold      bool
	underline bool
	fg        int // -1 default, 0..7
	bg        int // -1 default, 0..7
}

func defaultStyle() textStyle {
	return textStyle{fg: -1, bg: -1}
}

func (s textStyle) sgr() string {
	var parts []string
	if s.bold {
		parts = append(parts, "1")
	}
	if s.underline {
		parts = append(parts, "4")
	}
	if s.fg >= 0 && s.fg <= 7 {
		parts = append(parts, strconv.Itoa(30+s.fg))
	}
	if s.bg >= 0 && s.bg <= 7 {
		parts = append(parts, strconv.Itoa(40+s.bg))
	}
	if len(parts) == 0 {
		return "\x1b[m"
	}
	return "\x1b[0;" + strings.Join(parts, ";") + "m"
}

// HTMLToANSI converts new BBS sanitized rich HTML into VT100/ANSI text suitable
// for display in an 80x24 Term screen.
func HTMLToANSI(rawHTML string) string {
	if strings.TrimSpace(rawHTML) == "" {
		return ""
	}
	// Parse as fragment inside a body element.
	doc, err := html.Parse(strings.NewReader("<html><body>" + rawHTML + "</body></html>"))
	if err != nil {
		return htmlstd.UnescapeString(rawHTML)
	}
	var body *html.Node
	var findBody func(*html.Node)
	findBody = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "body" {
			body = n
			return
		}
		for c := n.FirstChild; c != nil && body == nil; c = c.NextSibling {
			findBody(c)
		}
	}
	findBody(doc)
	if body == nil {
		return ""
	}

	var out strings.Builder
	curEmitted := defaultStyle()
	inPre := false
	quoteDepth := 0
	atLineStart := true
	listDepth := 0

	emitStyle := func(st textStyle) {
		if st != curEmitted {
			out.WriteString(st.sgr())
			curEmitted = st
		}
	}
	writeNewline := func() {
		if curEmitted != defaultStyle() {
			out.WriteString("\x1b[m")
			curEmitted = defaultStyle()
		}
		out.WriteByte('\n')
		atLineStart = true
	}
	ensureBlankBreak := func() {
		s := out.String()
		if len(s) == 0 {
			return
		}
		if !strings.HasSuffix(s, "\n") {
			writeNewline()
		}
	}
	writePrefixIfNeeded := func() {
		if atLineStart && quoteDepth > 0 {
			emitStyle(textStyle{fg: 6, bg: -1})
			out.WriteString(strings.Repeat(": ", quoteDepth))
			atLineStart = false
		}
	}

	var walk func(n *html.Node, st textStyle)
	walk = func(n *html.Node, st textStyle) {
		switch n.Type {
		case html.TextNode:
			txt := n.Data
			if !inPre {
				// Collapse runs of internal whitespace/newlines unless inside <pre>.
				txt = strings.ReplaceAll(txt, "\r", "")
				if strings.TrimSpace(txt) == "" {
					if atLineStart {
						return
					}
					if strings.ContainsAny(txt, " \t\n") {
						txt = " "
					}
				} else {
					txt = strings.ReplaceAll(txt, "\n", " ")
				}
			}
			for i, part := range strings.Split(txt, "\n") {
				if i > 0 {
					writeNewline()
				}
				if part == "" {
					continue
				}
				writePrefixIfNeeded()
				eff := st
				if quoteDepth > 0 && eff.fg == -1 {
					eff.fg = 6
				}
				emitStyle(eff)
				out.WriteString(part)
				atLineStart = false
			}
			return

		case html.ElementNode:
			tag := strings.ToLower(n.Data)
			nextSt := st
			for _, a := range n.Attr {
				if a.Key == "style" {
					for _, decl := range strings.Split(a.Val, ";") {
						k, v, ok := strings.Cut(decl, ":")
						if !ok {
							continue
						}
						k = strings.ToLower(strings.TrimSpace(k))
						if c, ok := parseCSSColor(v); ok {
							idx, bright := nearestANSI(c)
							if k == "color" {
								nextSt.fg = idx
								if bright {
									nextSt.bold = true
								}
							} else if k == "background-color" {
								nextSt.bg = idx
							}
						}
					}
				}
			}
			switch tag {
			case "strong", "b":
				nextSt.bold = true
			case "u":
				nextSt.underline = true
			case "em", "i":
				if nextSt.fg == -1 {
					nextSt.fg = 3
				}
			case "h1", "h2", "h3", "h4", "h5", "h6":
				ensureBlankBreak()
				nextSt.bold = true
				if nextSt.fg == -1 {
					nextSt.fg = 3
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, nextSt)
				}
				writeNewline()
				return
			case "br":
				writeNewline()
				return
			case "hr":
				ensureBlankBreak()
				emitStyle(textStyle{fg: 6, bg: -1})
				out.WriteString(strings.Repeat("─", 40))
				writeNewline()
				return
			case "img":
				alt := ""
				src := ""
				for _, a := range n.Attr {
					if a.Key == "alt" {
						alt = a.Val
					} else if a.Key == "src" {
						src = a.Val
					}
				}
				if alt == "" {
					alt = "图片"
				}
				writePrefixIfNeeded()
				emitStyle(textStyle{bold: true, fg: 6, bg: -1})
				if src != "" {
					out.WriteString(fmt.Sprintf("[图片:%s %s]", alt, src))
				} else {
					out.WriteString(fmt.Sprintf("[图片:%s]", alt))
				}
				atLineStart = false
				return
			case "a":
				href := ""
				for _, a := range n.Attr {
					if a.Key == "href" {
						href = a.Val
					}
				}
				linkSt := nextSt
				linkSt.underline = true
				if linkSt.fg == -1 {
					linkSt.fg = 6
				}
				var labelBuf strings.Builder
				collectText(n, &labelBuf)
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, linkSt)
				}
				label := strings.TrimSpace(labelBuf.String())
				if href != "" && href != label && !strings.HasPrefix(href, "/users/") {
					emitStyle(textStyle{fg: 6, bg: -1})
					out.WriteString(" (" + href + ")")
				}
				return
			case "blockquote":
				ensureBlankBreak()
				quoteDepth++
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, nextSt)
				}
				quoteDepth--
				ensureBlankBreak()
				return
			case "pre":
				ensureBlankBreak()
				prevPre := inPre
				inPre = true
				codeSt := nextSt
				if codeSt.fg == -1 {
					codeSt.fg = 2
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, codeSt)
				}
				inPre = prevPre
				ensureBlankBreak()
				return
			case "code":
				isMath := false
				for _, a := range n.Attr {
					if a.Key == "data-math" {
						isMath = true
					}
				}
				codeSt := nextSt
				if codeSt.fg == -1 {
					codeSt.fg = 2
				}
				if isMath {
					writePrefixIfNeeded()
					emitStyle(textStyle{bold: true, fg: 3, bg: -1})
					out.WriteString("$")
					atLineStart = false
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, codeSt)
				}
				if isMath {
					emitStyle(textStyle{bold: true, fg: 3, bg: -1})
					out.WriteString("$")
				}
				return
			case "ul", "ol":
				ensureBlankBreak()
				listDepth++
				idx := 1
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.ElementNode && strings.ToLower(c.Data) == "li" {
						ensureBlankBreak()
						writePrefixIfNeeded()
						emitStyle(nextSt)
						indent := strings.Repeat("  ", listDepth-1)
						if tag == "ol" {
							out.WriteString(fmt.Sprintf("%s%d. ", indent, idx))
							idx++
						} else {
							out.WriteString(indent + "• ")
						}
						atLineStart = false
						for lc := c.FirstChild; lc != nil; lc = lc.NextSibling {
							walk(lc, nextSt)
						}
						ensureBlankBreak()
					}
				}
				listDepth--
				return
			case "p", "div", "tr":
				if !atLineStart {
					writeNewline()
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, nextSt)
				}
				if !atLineStart {
					writeNewline()
				}
				return
			case "td", "th":
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, nextSt)
				}
				out.WriteString("  ")
				return
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, nextSt)
			}
		}
	}

	for c := body.FirstChild; c != nil; c = c.NextSibling {
		walk(c, defaultStyle())
	}
	if curEmitted != defaultStyle() {
		out.WriteString("\x1b[m")
	}
	return strings.TrimRight(out.String(), "\n")
}

func collectText(n *html.Node, b *strings.Builder) {
	if n.Type == html.TextNode {
		b.WriteString(n.Data)
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		collectText(c, b)
	}
}

// ANSIToHTML converts Term editor text (which may include raw ESC[...m ANSI
// color codes from Esc f / Esc b / Esc r) into clean sanitized HTML accepted by
// the new BBS submission API (`<p>`, `<br>`, `<span style="color:...;background-color:...">`,
// `<strong>`, `<u>`).
func ANSIToHTML(ansiText string) string {
	ansiText = strings.ReplaceAll(ansiText, "\r\n", "\n")
	ansiText = strings.ReplaceAll(ansiText, "\r", "\n")
	lines := strings.Split(ansiText, "\n")

	var out strings.Builder
	st := defaultStyle()

	for _, line := range lines {
		out.WriteString("<p>")
		var seg strings.Builder
		flush := func() {
			if seg.Len() == 0 {
				return
			}
			escaped := htmlstd.EscapeString(seg.String())
			// Preserve leading or repeated spaces as &nbsp; so ASCII art aligns.
			escaped = preserveSpaces(escaped)
			seg.Reset()

			var styles []string
			if st.fg >= 0 && st.fg <= 7 {
				if st.bold {
					styles = append(styles, "color:"+ansiHexBright[st.fg])
				} else {
					styles = append(styles, "color:"+ansiHexNormal[st.fg])
				}
			}
			if st.bg >= 0 && st.bg <= 7 {
				styles = append(styles, "background-color:"+ansiHexNormal[st.bg])
			}
			inner := escaped
			if st.underline {
				inner = "<u>" + inner + "</u>"
			}
			if st.bold && st.fg < 0 {
				inner = "<strong>" + inner + "</strong>"
			}
			if len(styles) > 0 {
				out.WriteString(`<span style="` + strings.Join(styles, ";") + `">` + inner + `</span>`)
			} else {
				out.WriteString(inner)
			}
		}

		for i := 0; i < len(line); {
			if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
				j := i + 2
				for j < len(line) && !(line[j] >= 0x40 && line[j] <= 0x7e) {
					j++
				}
				if j < len(line) {
					flush()
					if line[j] == 'm' {
						applySGRParams(&st, line[i+2:j])
					}
					i = j + 1
					continue
				}
			}
			seg.WriteByte(line[i])
			i++
		}
		flush()
		if line == "" {
			out.WriteString("<br />")
		}
		out.WriteString("</p>")
	}
	return out.String()
}

func preserveSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' && (i == 0 || (i > 0 && s[i-1] == ' ')) {
			b.WriteString("&nbsp;")
		} else {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func applySGRParams(st *textStyle, params string) {
	if params == "" {
		*st = defaultStyle()
		return
	}
	for _, p := range strings.Split(params, ";") {
		if p == "" {
			*st = defaultStyle()
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		switch {
		case n == 0:
			*st = defaultStyle()
		case n == 1:
			st.bold = true
		case n == 4:
			st.underline = true
		case n == 22:
			st.bold = false
		case n == 24:
			st.underline = false
		case n >= 30 && n <= 37:
			st.fg = n - 30
		case n == 39:
			st.fg = -1
		case n >= 40 && n <= 47:
			st.bg = n - 40
		case n == 49:
			st.bg = -1
		case n >= 90 && n <= 97:
			st.fg = n - 90
			st.bold = true
		case n >= 100 && n <= 107:
			st.bg = n - 100
		}
	}
}

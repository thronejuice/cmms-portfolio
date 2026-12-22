package export

import (
	_ "embed"
	"fmt"
	"io"
	"strings"

	"codeberg.org/go-pdf/fpdf"
)

// Sarabun, under the SIL Open Font License in fonts/OFL.txt.
var (
	//go:embed fonts/Sarabun-Regular.ttf
	regular []byte
	//go:embed fonts/Sarabun-Bold.ttf
	bold []byte
)

const (
	margin    = 12.0
	rowHeight = 6.0
	pageWidth = 297.0
)

// PDF is made for printing on A4: the KPIs, then the main columns of the job list.
func PDF(w io.Writer, d Document) error {
	p := page{fpdf.New("L", "mm", "A4", "")}
	p.AddUTF8FontFromBytes("sarabun", "", regular)
	p.AddUTF8FontFromBytes("sarabun", "B", bold)
	p.SetTitle(d.Title, true)
	p.SetMargins(margin, margin, margin)
	p.SetAutoPageBreak(false, 0)
	p.SetFooterFunc(func() {
		p.SetFont("sarabun", "", 8)
		p.write(margin, 204, d.Title+"  "+d.Subtitle)
		p.right(pageWidth-margin, 204, fmt.Sprintf("หน้า %d", p.PageNo()))
	})
	p.SetDrawColor(200, 200, 200)

	p.AddPage()
	p.SetFont("sarabun", "B", 16)
	p.write(margin, 18, d.Title)
	p.SetFont("sarabun", "", 10)
	p.write(margin, 25, d.Subtitle)
	y := 36.0
	p.SetFont("sarabun", "B", 10)
	for i, r := range append([][3]any{summaryHead}, d.Summary...) {
		if i == 1 {
			p.SetFont("sarabun", "", 10)
		}
		p.write(margin, y, text(r[0]))
		for i, v := range r[1:] {
			s := text(v)
			if s == "" {
				s = "—"
			}
			p.right(margin+100+float64(i)*30, y, s)
		}
		p.Line(margin, y+2, margin+130, y+2)
		y += 7
	}

	var columns []int
	for i, c := range d.Columns {
		if c.Width > 0 {
			columns = append(columns, i)
		}
	}
	line := func(cell func(int) any) {
		x := margin
		for _, i := range columns {
			width := d.Columns[i].Width
			v := cell(i)
			if _, number := v.(float64); number {
				p.right(x+width-4, y, text(v))
			} else {
				p.write(x, y, p.fit(text(v), width-2))
			}
			x += width
		}
		p.Line(margin, y+2, x, y+2)
		y += rowHeight
	}
	for n, r := range d.Rows {
		if n == 0 || y > 195 {
			p.AddPage()
			y = 18
			p.SetFont("sarabun", "B", 8)
			line(func(i int) any { return d.Columns[i].Head })
			p.SetFont("sarabun", "", 8)
		}
		line(func(i int) any { return r[i] })
	}
	return p.Output(w)
}

type page struct{ *fpdf.Fpdf }

const (
	aboveVowels = "\u0e31\u0e34\u0e35\u0e36\u0e37\u0e47\u0e4d" // and nikhahit
	belowVowels = "\u0e38\u0e39\u0e3a"
	toneMarks   = "\u0e48\u0e49\u0e4a\u0e4b\u0e4c"
	tall        = "ปฝฟ"
)

// write draws one line of text. PDF readers do not stack Thai marks, so that is done here: a tone mark goes
// higher over a vowel, and marks move left of the long stem of a tall consonant.
func (p page) write(x, y float64, s string) {
	var plain strings.Builder
	flush := func() {
		if plain.Len() > 0 {
			p.Text(x, y, plain.String())
			x += p.width(plain.String())
			plain.Reset()
		}
	}
	_, size := p.GetFontSize()
	runes := []rune(strings.ReplaceAll(s, "\u0e33", "\u0e4d\u0e32")) // sara am is a mark and a letter
	var base rune
	raised := false
	for i, r := range runes {
		above, tone := strings.ContainsRune(aboveVowels, r), strings.ContainsRune(toneMarks, r)
		if !above && !tone {
			if !strings.ContainsRune(belowVowels, r) {
				base, raised = r, false
			}
			plain.WriteRune(r)
			continue
		}
		dx, dy := 0.0, 0.0
		if tone && (raised || i+1 < len(runes) && runes[i+1] == '\u0e4d') {
			dy = 0.3 * size
		}
		if strings.ContainsRune(tall, base) {
			dx = 0.14 * size
		}
		raised = raised || above
		if dx == 0 && dy == 0 {
			plain.WriteRune(r)
			continue
		}
		flush()
		p.Text(x-dx, y-dy, string(r))
	}
	flush()
}

func (p page) right(x, y float64, s string) { p.write(x-p.width(s), y, s) }

// width leaves out the marks, which take no room of their own.
func (p page) width(s string) float64 {
	s = strings.ReplaceAll(s, "\u0e33", "\u0e32")
	return p.GetStringWidth(strings.Map(func(r rune) rune {
		if strings.ContainsRune(aboveVowels+belowVowels+toneMarks, r) {
			return -1
		}
		return r
	}, s))
}

// fit shortens text to a width, without splitting a letter from its marks.
func (p page) fit(s string, width float64) string {
	s = strings.Join(strings.Fields(s), " ")
	if p.width(s) <= width {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && (p.width(string(r)+"…") > width) {
		r = r[:len(r)-1]
		for len(r) > 0 && strings.ContainsRune("เแโใไ", r[len(r)-1]) {
			r = r[:len(r)-1]
		}
	}
	return string(r) + "…"
}

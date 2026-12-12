package documents

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

var (
	objectPattern    = regexp.MustCompile(`(?s)(\d+) 0 obj(.*?)endobj`)
	referencePattern = regexp.MustCompile(`(\d+) 0 R`)
	fontPattern      = regexp.MustCompile(`/F(\d+) (\d+) 0 R`)
	rangePattern     = regexp.MustCompile(`<([0-9A-F]{4})><([0-9A-F]{4})><([0-9A-F]+)>`)
	glyphPattern     = regexp.MustCompile(`<([0-9A-F]*)>`)
)

type pdfFile map[int]string

func parsePDF(t *testing.T, data []byte) pdfFile {
	t.Helper()
	objects := pdfFile{}
	for _, match := range objectPattern.FindAllStringSubmatch(string(data), -1) {
		number, _ := strconv.Atoi(match[1])
		objects[number] = match[2]
	}
	if len(objects) == 0 {
		t.Fatal("no PDF objects found; is compression off?")
	}
	return objects
}

func (p pdfFile) reference(t *testing.T, body, key string) string {
	t.Helper()
	match := regexp.MustCompile(regexp.QuoteMeta(key) + `\s+(\d+) 0 R`).FindStringSubmatch(body)
	if match == nil {
		t.Fatalf("no %s reference in %q", key, body)
	}
	number, _ := strconv.Atoi(match[1])
	return p[number]
}

func stream(body string) string {
	start := strings.Index(body, "stream\n")
	end := strings.LastIndex(body, "endstream")
	if start < 0 || end < 0 {
		return ""
	}
	return body[start+len("stream\n") : end]
}

func (p pdfFile) toUnicode(t *testing.T, resources string) map[string]map[string]string {
	t.Helper()
	fonts := map[string]map[string]string{}
	for _, match := range fontPattern.FindAllStringSubmatch(resources, -1) {
		number, _ := strconv.Atoi(match[2])
		cmap := map[string]string{}
		for _, entry := range rangePattern.FindAllStringSubmatch(stream(p.reference(t, p[number], "/ToUnicode")), -1) {
			var units []uint16
			for index := 0; index+4 <= len(entry[3]); index += 4 {
				unit, _ := strconv.ParseUint(entry[3][index:index+4], 16, 16)
				units = append(units, uint16(unit))
			}
			cmap[entry[1]] = string(utf16.Decode(units))
		}
		fonts["/F"+match[1]] = cmap
	}
	return fonts
}

func pageTexts(t *testing.T, data []byte) []string {
	t.Helper()
	pdf := parsePDF(t, data)
	var pages string
	for _, body := range pdf {
		if strings.Contains(body, "/Type /Pages") {
			pages = body
		}
	}
	kids := pages[strings.Index(pages, "/Kids"):]
	kids = kids[:strings.Index(kids, "]")]
	var texts []string
	for _, kid := range referencePattern.FindAllStringSubmatch(kids, -1) {
		number, _ := strconv.Atoi(kid[1])
		page := pdf[number]
		fonts := pdf.toUnicode(t, pdf.reference(t, page, "/Resources"))
		texts = append(texts, decodeContent(stream(pdf.reference(t, page, "/Contents")), fonts))
	}
	return texts
}

func decodeContent(content string, fonts map[string]map[string]string) string {
	var text strings.Builder
	var font, lastY string
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 3 && fields[2] == "TD":
			if lastY != "" && fields[1] != lastY {
				text.WriteString("\n")
			}
			lastY = fields[1]
		case len(fields) > 1 && fields[1] != "" && strings.HasPrefix(fields[0], "/F") && strings.Contains(line, " Tf"):
			font = fields[0]
		case strings.HasSuffix(line, "TJ"):
			for _, group := range glyphPattern.FindAllStringSubmatch(line, -1) {
				for index := 0; index+4 <= len(group[1]); index += 4 {
					text.WriteString(fonts[font][group[1][index:index+4]])
				}
			}
		}
	}
	return text.String()
}

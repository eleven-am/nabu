package email

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"

	"github.com/eleven-am/nabu/internal/notify"
)

const (
	headerImageID = "horizon"
	dateLayout    = "2 January"
)

//go:embed layout.html
var layoutSource string

var layout = template.Must(template.New("layout").Funcs(template.FuncMap{
	"cid": func(id string) template.URL { return template.URL("cid:" + id) },
}).Parse(layoutSource))

type page struct {
	Content
	DateText string
	HeaderID string
}

func (c Content) HTML() (string, error) {
	var rendered bytes.Buffer
	if err := layout.Execute(&rendered, page{Content: c, DateText: c.Date.Format(dateLayout), HeaderID: headerImageID}); err != nil {
		return "", fmt.Errorf("render email %q: %w", c.Headline, err)
	}
	return rendered.String(), nil
}

func (c Content) Compose(to string) (notify.Message, error) {
	html, err := c.HTML()
	if err != nil {
		return notify.Message{}, err
	}
	header, err := headerPNG(c.Variant)
	if err != nil {
		return notify.Message{}, fmt.Errorf("render email header: %w", err)
	}
	images := append([]notify.InlineImage{{ContentID: headerImageID, MIMEType: "image/png", Data: header}}, c.Images...)
	return notify.Message{To: to, Subject: c.Headline, Body: c.PlainText(), HTML: html, Images: images}, nil
}

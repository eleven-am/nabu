package email

import (
	"fmt"
	"strings"
)

// PlainText renders the content as the plain-text body of the email, leaving out the
// parts the content does not have.
func (c Content) PlainText() string {
	var text strings.Builder
	text.WriteString(strings.ToUpper(c.Eyebrow) + "\n" + c.Headline + "\n")
	if c.Hero != nil {
		text.WriteString("\n" + c.Hero.String() + "\n")
	}
	if sentence := c.sentence(); sentence != "" {
		text.WriteString("\n" + sentence + "\n")
	}
	if len(c.Rows) > 0 {
		text.WriteString("\n")
		if c.RowsTitle != "" {
			text.WriteString(c.RowsTitle + "\n")
		}
		for _, row := range c.Rows {
			text.WriteString(plainRow(row) + "\n")
		}
	}
	if c.Aside != "" {
		text.WriteString("\n" + c.Aside + "\n")
	}
	if c.Action != nil {
		fmt.Fprintf(&text, "\n%s: %s\n", c.Action.Label, c.Action.URL)
	}
	text.WriteString("\n" + c.Reason)
	if c.Settings != nil {
		fmt.Fprintf(&text, " %s: %s", c.Settings.Label, c.Settings.URL)
	}
	text.WriteString("\n")
	return text.String()
}

func plainRow(row Row) string {
	parts := []string{row.Name}
	if row.Note != "" {
		parts = append(parts, row.Note)
	}
	if row.Amount != nil {
		parts = append(parts, row.Amount.String())
	}
	return "- " + strings.Join(parts, " · ")
}

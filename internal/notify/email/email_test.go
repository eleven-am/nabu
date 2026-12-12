package email_test

import (
	"bytes"
	"image/png"
	"math/big"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/brand/horizon"
	"github.com/eleven-am/nabu/internal/notify/email"
)

func sample() email.Content {
	hero, _ := email.MoneyAmount("15.990", "EUR", "")
	row, _ := email.MoneyAmount("15.99", "EUR", "−")
	return email.Content{
		Date:      time.Date(2026, time.December, 8, 9, 0, 0, 0, time.UTC),
		Variant:   horizon.Rising,
		Eyebrow:   "Price change",
		Headline:  "Netflix costs more now.",
		Hero:      &hero,
		Sentence:  []email.Span{{Text: "a month, up from €12.99 since 3 December. That’s "}, {Text: "€3.00 more a month", Accent: true}, {Text: ", €36.00 over a year."}},
		RowsTitle: "Last three payments",
		Rows:      []email.Row{{Mark: email.Mark{Color: "#c0793f"}, Name: "Netflix", Note: "3 December · new price", Amount: &row}},
		Aside:     "Next charge 3 January",
		Action:    &email.Link{Label: "Open Recurring", URL: "https://nabu.test/recurring"},
		Reason:    "You get this because price emails are on.",
		Settings:  &email.Link{Label: "Turn them off", URL: "https://nabu.test/settings"},
	}
}

func TestPlainTextCarriesEveryPartOfTheEmail(t *testing.T) {
	want := "PRICE CHANGE\nNetflix costs more now.\n\n€15.99\n\na month, up from €12.99 since 3 December. That’s €3.00 more a month, €36.00 over a year.\n\n" +
		"Last three payments\n- Netflix · 3 December · new price · −€15.99\n\nNext charge 3 January\n\nOpen Recurring: https://nabu.test/recurring\n\n" +
		"You get this because price emails are on. Turn them off: https://nabu.test/settings\n"

	if got := sample().PlainText(); got != want {
		t.Fatalf("plain text =\n%q\nwant\n%q", got, want)
	}
}

func TestPlainTextOmitsWhatTheEmailDoesNotHave(t *testing.T) {
	content := email.Content{Eyebrow: "Mail server", Headline: "Mail is working.", Reason: "You get this because you asked for a test."}

	want := "MAIL SERVER\nMail is working.\n\nYou get this because you asked for a test.\n"
	if got := content.PlainText(); got != want {
		t.Fatalf("plain text = %q, want %q", got, want)
	}
}

func TestHTMLShowsTheContentLinksAndTheDarkPalette(t *testing.T) {
	html, err := sample().HTML()
	if err != nil {
		t.Fatal(err)
	}

	for _, fragment := range []string{
		"Netflix costs more now.", "8 December", "Price change", `href="https://nabu.test/recurring"`, `href="https://nabu.test/settings"`,
		`src="cid:horizon"`, "€3.00 more a month", "prefers-color-scheme: dark", `name="color-scheme"`, "background:#c0793f", "3 December · new price",
	} {
		if !strings.Contains(html, fragment) {
			t.Errorf("html lacks %q", fragment)
		}
	}
}

func TestHTMLWithoutALinkHasNoButton(t *testing.T) {
	content := sample()
	content.Action, content.Settings = nil, nil

	html, err := content.HTML()
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(html, "<a ") || strings.Contains(html, "Open Recurring") {
		t.Errorf("html has a link although none was given: %s", html)
	}
}

func TestHTMLEscapesUserText(t *testing.T) {
	content := sample()
	content.Headline = `<script>alert(1)</script> & Co costs more now.`
	content.Rows[0].Name = `AT&T <b>`

	html, err := content.HTML()
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(html, "<script>") || strings.Contains(html, "<b>") || !strings.Contains(html, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; Co") || !strings.Contains(html, "AT&amp;T &lt;b&gt;") {
		t.Errorf("user text is not escaped: %s", html)
	}
}

func TestAPayeeLogoIsInlinedByContentID(t *testing.T) {
	content := sample()
	content.Rows[0].Mark = email.Mark{ImageID: "logo-1"}

	html, err := content.HTML()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(html, `src="cid:logo-1"`) {
		t.Errorf("html does not reference the inline logo: %s", html)
	}
}

func TestComposeInlinesTheHeaderAndKeepsTheCallersImages(t *testing.T) {
	content := sample()
	content.Images = nil

	message, err := content.Compose("ana@example.test")
	if err != nil {
		t.Fatal(err)
	}

	if message.To != "ana@example.test" || message.Subject != "Netflix costs more now." || message.Body != content.PlainText() || message.HTML == "" {
		t.Fatalf("message = %+v", message)
	}
	if len(message.Images) != 1 || message.Images[0].ContentID != "horizon" || message.Images[0].MIMEType != "image/png" {
		t.Fatalf("images = %+v", message.Images)
	}
}

func TestHeaderImageDecodesAtTwiceTheDisplayedSizeAndIsDeterministic(t *testing.T) {
	calm := sample()
	calm.Variant = horizon.Calm
	first, err := calm.Compose("a@example.test")
	if err != nil {
		t.Fatal(err)
	}
	again, err := calm.Compose("a@example.test")
	if err != nil {
		t.Fatal(err)
	}
	rising, err := sample().Compose("a@example.test")
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := png.Decode(bytes.NewReader(first.Images[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	if size := decoded.Bounds().Size(); size.X != 1200 || size.Y != 400 {
		t.Errorf("header is %dx%d, want 1200x400", size.X, size.Y)
	}
	if !bytes.Equal(first.Images[0].Data, again.Images[0].Data) {
		t.Error("the calm header differs between renders")
	}
	if bytes.Equal(first.Images[0].Data, rising.Images[0].Data) {
		t.Error("the rising header equals the calm one")
	}
}

func TestMoneyAmountOfAnExactValueRoundsOnceToTheCurrencyMinorUnit(t *testing.T) {
	value, _ := new(big.Rat).SetString("2.0049")
	if got, want := email.MoneyAmountOf(value, "EUR", ""), (email.Amount{Symbol: "€", Whole: "2", Fraction: ".00"}); got != want {
		t.Fatalf("MoneyAmountOf(2.0049 EUR) = %+v, want %+v", got, want)
	}
	third := big.NewRat(1000, 3)
	if got, want := email.MoneyAmountOf(third, "KWD", ""), (email.Amount{Symbol: "KWD ", Whole: "333", Fraction: ".333"}); got != want {
		t.Fatalf("MoneyAmountOf(1000/3 KWD) = %+v, want %+v", got, want)
	}
}

func TestMoneyAmountSplitsTheSignSymbolWholeAndFraction(t *testing.T) {
	tests := map[string]struct {
		value, currency, sign string
		want                  email.Amount
	}{
		"euro":                  {"15.990", "EUR", "", email.Amount{Symbol: "€", Whole: "15", Fraction: ".99"}},
		"thousands":             {"1234567.5", "USD", "−", email.Amount{Sign: "−", Symbol: "$", Whole: "1,234,567", Fraction: ".50"}},
		"unknown currency":      {"3", "XYZ", "", email.Amount{Symbol: "XYZ ", Whole: "3", Fraction: ".00"}},
		"negative value":        {"-2.5", "GBP", "", email.Amount{Symbol: "£", Whole: "2", Fraction: ".50"}},
		"yen has no minor unit": {"1234.5", "JPY", "", email.Amount{Symbol: "¥", Whole: "1,235"}},
		"dinar has three":       {"1.2345", "KWD", "−", email.Amount{Sign: "−", Symbol: "KWD ", Whole: "1", Fraction: ".235"}},
		"lettered symbol":       {"40", "CHF", "", email.Amount{Symbol: "CHF ", Whole: "40", Fraction: ".00"}},
		"lower-case code":       {"7", "eur", "", email.Amount{Symbol: "€", Whole: "7", Fraction: ".00"}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := email.MoneyAmount(test.value, test.currency, test.sign)
			if err != nil || got != test.want {
				t.Fatalf("MoneyAmount = %+v, %v; want %+v", got, err, test.want)
			}
		})
	}
	if _, err := email.MoneyAmount("abc", "EUR", ""); err == nil {
		t.Error("a non-number was accepted")
	}
}

func TestAPayeeWithoutALogoIsABareDotAndALogoSitsOnTheFaintTint(t *testing.T) {
	content := sample()
	dot, err := content.HTML()
	if err != nil {
		t.Fatal(err)
	}
	content.Rows[0].Mark = email.Mark{ImageID: "logo-1"}
	logo, err := content.HTML()
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(dot, `class="mark"`) || !strings.Contains(dot, "width:6px;height:6px;border-radius:50%;background:#c0793f") {
		t.Errorf("the dot fallback has a tinted disc or lacks the 6px dot: %s", dot)
	}
	if !strings.Contains(logo, `class="mark"`) || !strings.Contains(logo, `width="16" height="16"`) || !strings.Contains(logo, "background:rgba(23,22,20,0.06)") {
		t.Errorf("the logo is not a 16px image on the faint 28px tint: %s", logo)
	}
}

func TestAHeroWithoutASymbolIsJustTheText(t *testing.T) {
	content := email.Content{Eyebrow: "Invitation", Headline: "You’re invited to nabu.", Hero: &email.Amount{Whole: "K7Q-2MX"}, Reason: "Ignore this if unexpected."}

	html, err := content.HTML()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(html, "K7Q-2MX") || strings.Contains(html, "line-height:46px") {
		t.Errorf("hero is not the bare code: %s", html)
	}
	want := "INVITATION\nYou’re invited to nabu.\n\nK7Q-2MX\n\nIgnore this if unexpected.\n"
	if got := content.PlainText(); got != want {
		t.Errorf("plain text = %q, want %q", got, want)
	}
}

func TestHTMLMakesNoRemoteRequestsBeyondTheFontStylesheetAndNabuLinks(t *testing.T) {
	html, err := sample().HTML()
	if err != nil {
		t.Fatal(err)
	}

	allowed := map[string]bool{
		"https://nabu.test/recurring": true,
		"https://nabu.test/settings":  true,
		"https://fonts.googleapis.com/css2?family=Geist:wght@200;300;400;500;600&display=swap": true,
	}
	for _, found := range regexp.MustCompile(`https?://[^"'\s)<>]+`).FindAllString(html, -1) {
		if !allowed[found] {
			t.Errorf("html reaches %q", found)
		}
	}
}

func TestAnApproximateAmountReadsAboutInTheTextAndTheHTML(t *testing.T) {
	content := sample()
	content.Rows[0].Amount.Approximate = true

	html, err := content.HTML()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(content.PlainText(), "- Netflix · 3 December · new price · about −€15.99\n") {
		t.Errorf("plain text lacks the approximate row: %q", content.PlainText())
	}
	if !strings.Contains(html, `about <span class="ink3" style="color:#8a857c">−€</span>15`) {
		t.Errorf("html lacks the approximate row amount: %s", html)
	}
}

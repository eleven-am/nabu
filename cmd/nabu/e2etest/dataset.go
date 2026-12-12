package e2etest

import (
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
)

const (
	historyMonths = 3

	mainConnectionCode     = "dev-code-main"
	expiringConnectionCode = "dev-code-expiring"

	euroAccountUID      = "dev-eur-current"
	savingsAccountUID   = "dev-eur-savings"
	poundAccountUID     = "dev-gbp-current"
	unusableAccountUID  = "dev-legacy"
	expiringSessionDays = 3

	currentAccountIBAN = "FR7630006000011234567890189"
	savingsAccountIBAN = "FR2730006000019876543210182"
)

var frenchAccountUIDs = []string{euroAccountUID, savingsAccountUID, unusableAccountUID}

type connection struct {
	code       string
	aspspName  string
	country    string
	sessionID  string
	validUntil time.Time
	accounts   []enablebanking.AccountResponse
}

func connections(now time.Time) []connection {
	return []connection{
		{
			code:       mainConnectionCode,
			aspspName:  "Boursorama",
			country:    "FR",
			sessionID:  "dev-session-main",
			validUntil: now.AddDate(0, 3, 0),
			accounts: []enablebanking.AccountResponse{
				{UID: euroAccountUID, AccountID: enablebanking.AccountIdentifier{IBAN: currentAccountIBAN}, Name: "Current account", Currency: "EUR", CashAccountType: "CACC"},
				{UID: savingsAccountUID, AccountID: enablebanking.AccountIdentifier{IBAN: savingsAccountIBAN}, Name: "Livret A", Currency: "EUR", CashAccountType: "SVGS"},
				{UID: unusableAccountUID, AccountID: enablebanking.AccountIdentifier{IBAN: "FR7612345678901234567890123"}, Name: "Legacy account", Currency: "XXX", CashAccountType: "SVGS"},
			},
		},
		{
			code:       expiringConnectionCode,
			aspspName:  "Monzo",
			country:    "GB",
			sessionID:  "dev-session-expiring",
			validUntil: now.AddDate(0, 0, expiringSessionDays),
			accounts: []enablebanking.AccountResponse{
				{UID: poundAccountUID, AccountID: enablebanking.AccountIdentifier{IBAN: "GB29NWBK60161331926819"}, Name: "Pound account", Currency: "GBP", CashAccountType: "CACC"},
			},
		},
	}
}

type demoHistory struct {
	euro    *ledger
	savings *ledger
	pound   *ledger
	legacy  *ledger
	trip    trip
}

func (h *demoHistory) ledgers() []*ledger {
	return []*ledger{h.euro, h.savings, h.pound, h.legacy}
}

func (h *demoHistory) ledgerOf(accountUID string) (*ledger, bool) {
	for _, l := range h.ledgers() {
		if l.accountUID == accountUID {
			return l, true
		}
	}
	return nil, false
}

func (b *Bank) stageConnections(now time.Time) {
	for _, c := range connections(now) {
		b.fake.AddSession(c.code, enablebanking.SessionResponse{
			SessionID: c.sessionID,
			ASPSP:     enablebanking.ASPSP{Name: c.aspspName, Country: c.country},
			Access:    enablebanking.SessionAccess{ValidUntil: c.validUntil},
			Accounts:  c.accounts,
		})
	}
}

func (b *Bank) stageHistory(now time.Time) *demoHistory {
	history := buildHistory(now)
	for _, l := range history.ledgers() {
		b.publish(l)
		b.publishClosingBalance(l)
	}
	return history
}

func (b *Bank) stageSecondBatch(history *demoHistory, now time.Time) {
	yesterday := now.AddDate(0, 0, -1)
	history.euro.cardPurchase(yesterday, paul, 480)
	history.euro.cardPurchase(yesterday, uber, 1735)
	history.euro.cardPurchase(now, amazon, 6290)
	b.publish(history.euro)
	b.publishClosingBalance(history.euro)
}

func (b *Bank) refuseFrenchTransactions() {
	for _, uid := range frenchAccountUIDs {
		b.fake.Fail(transactionsPath(uid), ebfake.Fault{Status: http.StatusServiceUnavailable, Body: "the bank is unavailable"})
	}
}

func (b *Bank) restoreFrenchTransactions() {
	for _, uid := range frenchAccountUIDs {
		b.fake.ClearFault(transactionsPath(uid))
	}
}

func (b *Bank) failPoundTransactions() {
	b.fake.Fail(transactionsPath(poundAccountUID), ebfake.Fault{Status: http.StatusBadRequest, Body: "the bank refused this account"})
}

func (b *Bank) restorePoundTransactions() {
	b.fake.ClearFault(transactionsPath(poundAccountUID))
}

func transactionsPath(accountUID string) string {
	return "/accounts/" + accountUID + "/transactions"
}

func buildHistory(now time.Time) *demoHistory {
	history := &demoHistory{
		euro:    &ledger{accountUID: euroAccountUID, currency: "EUR", opening: 145000},
		savings: &ledger{accountUID: savingsAccountUID, currency: "EUR", opening: 520000},
		pound:   &ledger{accountUID: poundAccountUID, currency: "GBP", opening: 64000},
		legacy:  &ledger{accountUID: unusableAccountUID, currency: "XXX"},
		trip:    lisbonWeekend(now),
	}
	habits := rand.New(rand.NewPCG(7, 11))
	start := firstOfMonth(now).AddDate(0, -historyMonths, 0)
	for date := start; date.Before(dayStart(now)); date = date.AddDate(0, 0, 1) {
		history.addMonthlyBills(date, now)
		history.addPoundSpending(date)
		if history.trip.covers(date) {
			history.trip.spend(history.euro, date)
			continue
		}
		history.euro.addEverydaySpending(date, habits)
	}
	return history
}

func (h *demoHistory) addMonthlyBills(date, now time.Time) {
	switch date.Day() {
	case 1:
		h.euro.transferIn(date, acmePayroll, "SALAIRE ACME", 320000)
	case 2:
		h.euro.transferOut(date, landlord, "LOYER", 95000)
	case 3:
		h.moveToSavings(date, 30000)
	case 5:
		h.euro.cardPurchase(date, netflix, netflixPrice(date, now))
	case 8:
		h.euro.directDebit(date, edf, "PRLV SEPA EDF ECHEANCE", 7840)
	case 9:
		h.euro.cardPurchase(date, spotify, 1099)
	case 11:
		h.euro.directDebit(date, fibrelia, "PRLV SEPA FIBRELIA BOX FIBRE", 2999)
	case 12:
		h.euro.cardPurchase(date, fitnessPark, 2999)
	case 13:
		if h.trip.monthOf(date) {
			h.moveFromSavings(date, 40000)
		}
	case 21:
		if sameMonth(date, firstOfMonth(now).AddDate(0, -2, 0)) {
			h.euro.cardPurchase(date, airFrance, 21400)
		}
	case 20:
		h.euro.directDebit(date, bouygues, "PRLV SEPA BOUYGUES TELECOM FORFAIT", 1999)
	case 23:
		h.euro.cardPurchase(date, iCloud, 299)
	case 26:
		h.euro.cardPurchase(date, youtubePremium, 1299)
	case 27:
		h.euro.cardPurchase(date, googleOne, 199)
	}
}

func netflixPrice(date, now time.Time) cents {
	if date.Before(firstOfMonth(now).AddDate(0, -1, 0)) {
		return 1349
	}
	return 1599
}

func (h *demoHistory) moveToSavings(date time.Time, amount cents) {
	h.euro.transferOut(date, leoSavings, "VIR EPARGNE", amount)
	h.savings.transferIn(date, leoCurrent, "VIR EPARGNE", amount)
}

func (h *demoHistory) moveFromSavings(date time.Time, amount cents) {
	h.savings.transferOut(date, leoCurrent, "VIR WEEKEND", amount)
	h.euro.transferIn(date, leoSavings, "VIR WEEKEND", amount)
}

func (h *demoHistory) addPoundSpending(date time.Time) {
	switch date.Day() {
	case 6:
		h.pound.cardPurchase(date, pret, 845)
	case 12:
		h.pound.cardPurchase(date, marksAndSpencer, 1475)
	case 19:
		h.pound.cardPurchase(date, tesco, 3260)
	case 25:
		h.pound.cardPurchase(date, transportForLondon, 2840)
	}
}

func (l *ledger) addEverydaySpending(date time.Time, habits *rand.Rand) {
	for range purchasesPerDay[habits.IntN(len(purchasesPerDay))] {
		habit := pickHabit(habits)
		shop := habit.shops[habits.IntN(len(habit.shops))]
		l.cardPurchase(date, shop, habit.least+cents(habits.Int64N(int64(habit.most-habit.least)+1)))
	}
}

var purchasesPerDay = []int{0, 1, 1, 2, 2, 2, 3, 3, 3, 4}

type spendingHabit struct {
	shops  []merchant
	weight int
	least  cents
	most   cents
}

func pickHabit(habits *rand.Rand) spendingHabit {
	total := 0
	for _, habit := range everydayHabits {
		total += habit.weight
	}
	pick := habits.IntN(total)
	for _, habit := range everydayHabits {
		if pick < habit.weight {
			return habit
		}
		pick -= habit.weight
	}
	return everydayHabits[len(everydayHabits)-1]
}

var everydayHabits = []spendingHabit{
	{shops: []merchant{carrefourMarket, leclerc, superU, lidl}, weight: 26, least: 800, most: 7200},
	{shops: []merchant{paul}, weight: 6, least: 250, most: 1200},
	{shops: []merchant{starbucks, briocheDoree}, weight: 18, least: 280, most: 690},
	{shops: []merchant{lePetitBistro, burgerKing, dominos, uberEats}, weight: 12, least: 1100, most: 4600},
	{shops: []merchant{uber, navigo}, weight: 14, least: 190, most: 2400},
	{shops: []merchant{shell, totalEnergies}, weight: 3, least: 4500, most: 7200},
	{shops: []merchant{amazon, uniqlo, fnac, decathlon}, weight: 8, least: 1200, most: 6400},
	{shops: []merchant{pharmacieCentrale}, weight: 4, least: 450, most: 2800},
	{shops: []merchant{pathe}, weight: 3, least: 1050, most: 2400},
	{shops: []merchant{laPoste}, weight: 1, least: 180, most: 1450},
	{shops: []merchant{sncfConnect}, weight: 2, least: 2500, most: 7900},
	{shops: []merchant{bookingCom, airbnb, holidayInn}, weight: 2, least: 9000, most: 18000},
}

type trip struct {
	name      string
	note      string
	first     time.Time
	last      time.Time
	purchases map[int][]tripPurchase
}

type tripPurchase struct {
	shop   merchant
	amount cents
}

func lisbonWeekend(now time.Time) trip {
	first := firstOfMonth(now).AddDate(0, -1, 14)
	return trip{
		name:  "Lisbon weekend",
		note:  "Three days in Lisbon",
		first: first,
		last:  first.AddDate(0, 0, 2),
		purchases: map[int][]tripPurchase{
			0: {{uber, 2460}, {easyJet, 18940}, {pasteisDeBelem, 840}, {radisson, 21200}},
			1: {{carris, 640}, {oceanario, 2200}, {timeOutMarket, 3850}, {pingoDoce, 1485}},
			2: {{aCevicheria, 4600}, {bolt, 1580}},
		},
	}
}

func (t trip) covers(date time.Time) bool {
	return !date.Before(t.first) && !date.After(t.last)
}

func (t trip) monthOf(date time.Time) bool {
	return sameMonth(date, t.first)
}

func (t trip) spend(l *ledger, date time.Time) {
	for _, purchase := range t.purchases[int(date.Sub(t.first).Hours()/24)] {
		l.cardPurchase(date, purchase.shop, purchase.amount)
	}
}

func (t trip) purchaseCount() int {
	count := 0
	for _, day := range t.purchases {
		count += len(day)
	}
	return count
}

func sameMonth(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month()
}

func firstOfMonth(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func dayStart(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
}

var (
	acmePayroll = counterparty{name: "ACME Payroll", iban: "FR7630004000031234567890143"}
	landlord    = counterparty{name: "SCI Les Tilleuls", iban: "FR4717569000400123456789012"}
	leoCurrent  = counterparty{name: "Leo Morel", iban: currentAccountIBAN}
	leoSavings  = counterparty{name: "Leo Morel", iban: savingsAccountIBAN}
)

var (
	carrefourMarket   = merchant{name: "Carrefour Market", categoryCode: "5411", website: "carrefour.fr"}
	leclerc           = merchant{name: "E.Leclerc", categoryCode: "5411", website: "e.leclerc"}
	superU            = merchant{name: "Super U", categoryCode: "5411", website: "magasins-u.com"}
	lidl              = merchant{name: "Lidl", categoryCode: "5411", website: "lidl.co.uk"}
	paul              = merchant{name: "PAUL", categoryCode: "5462", website: "paul-uk.com"}
	briocheDoree      = merchant{name: "Brioche Dorée", categoryCode: "5814", website: "briochedoree.com"}
	starbucks         = merchant{name: "Starbucks", categoryCode: "5814", website: "starbucks.fr"}
	lePetitBistro     = merchant{name: "Le Petit Bistro", categoryCode: "5812"}
	burgerKing        = merchant{name: "Burger King", categoryCode: "5814", website: "burgerking.com"}
	dominos           = merchant{name: "Domino's Pizza", categoryCode: "5814", website: "dominos.fr"}
	uberEats          = merchant{name: "Uber Eats", categoryCode: "5812", website: "ubereats.com"}
	uber              = merchant{name: "Uber", categoryCode: "4121", website: "uber.com"}
	navigo            = merchant{name: "Île-de-France Mobilités", categoryCode: "4111", website: "iledefrance-mobilites.fr"}
	sncfConnect       = merchant{name: "SNCF Connect", categoryCode: "4112", website: "sncf-connect.com"}
	shell             = merchant{name: "Shell", categoryCode: "5541"}
	totalEnergies     = merchant{name: "TotalEnergies", categoryCode: "5541"}
	amazon            = merchant{name: "Amazon", categoryCode: "5399", website: "amazon.fr"}
	uniqlo            = merchant{name: "Uniqlo", categoryCode: "5651", website: "uniqlo.com"}
	fnac              = merchant{name: "Fnac", categoryCode: "5732"}
	decathlon         = merchant{name: "Decathlon", categoryCode: "5941"}
	pharmacieCentrale = merchant{name: "Pharmacie Centrale", categoryCode: "5912"}
	pathe             = merchant{name: "Pathé", categoryCode: "7832", website: "pathe.fr"}
	laPoste           = merchant{name: "La Poste", categoryCode: "9402", website: "laposte.fr"}
	bookingCom        = merchant{name: "Booking.com", categoryCode: "4722", website: "booking.com"}
	airbnb            = merchant{name: "Airbnb", categoryCode: "7011", website: "airbnb.com"}
	holidayInn        = merchant{name: "Holiday Inn", categoryCode: "7011", website: "ihg.com"}
	airFrance         = merchant{name: "Air France", categoryCode: "4511", website: "airfrance.com"}

	netflix        = merchant{name: "Netflix", categoryCode: "4899"}
	spotify        = merchant{name: "Spotify", categoryCode: "5815", website: "spotify.com"}
	youtubePremium = merchant{name: "YouTube Premium", categoryCode: "5815", website: "youtube.com"}
	iCloud         = merchant{name: "Apple iCloud", categoryCode: "5818", website: "apple.com"}
	googleOne      = merchant{name: "Google One", categoryCode: "5818", website: "google.com"}
	fitnessPark    = merchant{name: "Fitness Park", categoryCode: "7997", website: "fitnesspark.fr"}
	edf            = merchant{name: "EDF", website: "particulier.edf.fr"}
	fibrelia       = merchant{name: "Fibrelia"}
	bouygues       = merchant{name: "Bouygues Telecom", website: "bouyguestelecom.fr"}

	easyJet        = merchant{name: "easyJet", categoryCode: "4511", website: "easyjet.com"}
	radisson       = merchant{name: "Radisson Blu Lisbon", categoryCode: "7011", website: "radissonhotels.com"}
	pasteisDeBelem = merchant{name: "Pastéis de Belém", categoryCode: "5814"}
	carris         = merchant{name: "Carris", categoryCode: "4111"}
	oceanario      = merchant{name: "Oceanário de Lisboa", categoryCode: "7991"}
	timeOutMarket  = merchant{name: "Time Out Market Lisboa", categoryCode: "5812"}
	pingoDoce      = merchant{name: "Pingo Doce", categoryCode: "5411"}
	aCevicheria    = merchant{name: "A Cevicheria", categoryCode: "5812"}
	bolt           = merchant{name: "Bolt", categoryCode: "4121"}

	pret               = merchant{name: "Pret A Manger", categoryCode: "5814", website: "pret.com"}
	tesco              = merchant{name: "Tesco", categoryCode: "5411", website: "tesco.com"}
	marksAndSpencer    = merchant{name: "M&S Food", categoryCode: "5411", website: "marksandspencer.com"}
	transportForLondon = merchant{name: "Transport for London", categoryCode: "4111", website: "tfl.gov.uk"}
)

var demoMerchants = []merchant{
	carrefourMarket, leclerc, superU, lidl, paul, briocheDoree, starbucks, lePetitBistro, burgerKing, dominos, uberEats,
	uber, navigo, sncfConnect, shell, totalEnergies, amazon, uniqlo, fnac, decathlon, pharmacieCentrale, pathe, laPoste,
	bookingCom, airbnb, holidayInn, airFrance, netflix, spotify, youtubePremium, iCloud, googleOne, fitnessPark, edf, fibrelia, bouygues,
	easyJet, radisson, pasteisDeBelem, carris, oceanario, timeOutMarket, pingoDoce, aCevicheria, bolt,
	pret, tesco, marksAndSpencer, transportForLondon,
}

func (l *ledger) merchantsWithWebsites() []merchant {
	var found []merchant
	for _, shop := range demoMerchants {
		if shop.website != "" && l.pays(shop) {
			found = append(found, shop)
		}
	}
	return found
}

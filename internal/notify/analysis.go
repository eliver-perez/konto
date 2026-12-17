package notify

import (
	"fmt"
	"strings"
)

// Tipos de correo de los avisos del análisis (sección 13.2, etapa 8).
const (
	// KindBudgetAlert avisa que un tope llegó al porcentaje del primer aviso o al 100 %.
	KindBudgetAlert = "budget_alert"
	// KindRecurringAlert avisa de cargos recurrentes nuevos, que subieron de precio o que no
	// llegaron.
	KindRecurringAlert = "recurring_alert"
	// KindWeeklySummary es el resumen semanal de los lunes.
	KindWeeklySummary = "weekly_summary"
)

// BudgetNotice son los datos de un aviso de tope: la categoría, el tope, lo gastado en el mes y
// el umbral que cruzó.
type BudgetNotice struct {
	SpaceName    string
	CategoryName string
	Currency     string
	// Month es el mes del tope, AAAA-MM.
	Month      string
	LimitCents int64
	SpentCents int64
	// Percent es lo gastado como porcentaje del tope y Threshold, el umbral que se cruzó (100 es
	// el tope completo).
	Percent   int
	Threshold int
	// Link abre los topes en Konto; vacío si no hay dirección pública configurada.
	Link string
}

// BudgetAlert arma el aviso de que un tope llegó al porcentaje del primer aviso o al 100 %
// (sección 13.1). Lleva la categoría, el tope, lo gastado y lo que queda.
func BudgetAlert(recipient Recipient, notice BudgetNotice) Message {
	category := "«" + notice.CategoryName + "»"
	subject := fmt.Sprintf("Vas en el %d %% del tope de %s", notice.Percent, notice.CategoryName)
	lead := fmt.Sprintf("En el espacio «%s» ya gastaste el %d %% del tope de %s de %s.", notice.SpaceName, notice.Percent, category, formatMonthName(notice.Month))
	if notice.Threshold >= 100 {
		subject = "Llegaste al tope de " + notice.CategoryName
		lead = fmt.Sprintf("En el espacio «%s» ya llegaste al tope de %s de %s.", notice.SpaceName, category, formatMonthName(notice.Month))
	}
	remaining := notice.LimitCents - notice.SpentCents
	details := []detail{
		{Label: "Tope del mes", Value: FormatMoney(notice.LimitCents, notice.Currency)},
		{Label: "Gastado", Value: FormatMoney(notice.SpentCents, notice.Currency)},
	}
	if remaining >= 0 {
		details = append(details, detail{Label: "Queda", Value: FormatMoney(remaining, notice.Currency)})
	} else {
		details = append(details, detail{Label: "Te pasaste por", Value: FormatMoney(-remaining, notice.Currency)})
	}
	return render(recipient.Email, KindBudgetAlert, content{
		Subject:     subject,
		Greeting:    recipient.greeting(),
		Paragraphs:  []string{lead},
		ActionLabel: "Ver los topes",
		ActionURL:   notice.Link,
		Details:     details,
		Closing: []string{
			"Te avisamos una sola vez por mes en cada umbral del tope.",
			"Recibes este aviso porque eres Titular del espacio. Puedes desactivarlo en «Mi cuenta», en «Mis avisos».",
		},
	})
}

// RecurringItem es una serie de un aviso de recurrentes.
type RecurringItem struct {
	// Kind es new (nueva), price_up (subió de precio) o missing (no llegó).
	Kind      string
	Name      string
	Frequency string
	Currency  string
	// AmountCents es el cargo típico; LastCents, el último (en el de precio).
	AmountCents int64
	LastCents   int64
	// Date es el último cargo (nueva y precio) o la fecha esperada (no llegó), AAAA-MM-DD.
	Date string
}

// RecurringNotice son los datos de un aviso de recurrentes de un espacio, con todas las series
// que tocan en la revisión del día.
type RecurringNotice struct {
	SpaceName string
	Items     []RecurringItem
	// Link abre «Gastos fijos» en Konto; vacío si no hay dirección pública configurada.
	Link string
}

// RecurringAlert arma el aviso de cargos recurrentes (sección 12.2): los nuevos por confirmar,
// los que subieron de precio y los que no llegaron, en un solo correo por espacio.
func RecurringAlert(recipient Recipient, notice RecurringNotice) Message {
	var counts []string
	added := map[string]int{}
	for _, item := range notice.Items {
		added[item.Kind]++
	}
	if count := added["new"]; count > 0 {
		counts = append(counts, plural(count, "nuevo", "nuevos"))
	}
	if count := added["price_up"]; count > 0 {
		counts = append(counts, plural(count, "subió de precio", "subieron de precio"))
	}
	if count := added["missing"]; count > 0 {
		counts = append(counts, plural(count, "no llegó", "no llegaron"))
	}
	details := make([]detail, 0, len(notice.Items))
	for _, item := range notice.Items {
		details = append(details, detail{Label: item.Name, Value: recurringLine(item)})
	}
	return render(recipient.Email, KindRecurringAlert, content{
		Subject:  fmt.Sprintf("Cargos recurrentes en «%s»: %s", notice.SpaceName, strings.Join(counts, ", ")),
		Greeting: recipient.greeting(),
		Paragraphs: []string{
			fmt.Sprintf("Konto revisó los cargos que se repiten en el espacio «%s» y encontró esto:", notice.SpaceName),
		},
		ActionLabel: "Ver los gastos fijos",
		ActionURL:   notice.Link,
		Details:     details,
		Closing: []string{
			"Confirma o ignora los cargos nuevos en «Gastos fijos». Si un cargo dejó de existir, márcalo como terminado.",
			"Recibes este aviso porque eres Titular del espacio. Puedes desactivarlo en «Mi cuenta», en «Mis avisos».",
		},
	})
}

// recurringLine describe una serie del aviso según lo que pasó con ella.
func recurringLine(item RecurringItem) string {
	amount := FormatMoney(item.AmountCents, item.Currency)
	switch item.Kind {
	case "price_up":
		return fmt.Sprintf("subió de %s a %s (%s)", amount, FormatMoney(item.LastCents, item.Currency), FormatDate(item.Date))
	case "missing":
		return fmt.Sprintf("no llegó el cargo de %s esperado el %s", amount, FormatDate(item.Date))
	default:
		return fmt.Sprintf("nuevo, %s de %s por confirmar", strings.ToLower(item.Frequency), amount)
	}
}

// WeeklyCategory es una categoría con su gasto de la semana.
type WeeklyCategory struct {
	Name  string
	Cents int64
}

// WeeklyPayment es un pago de tarjeta próximo del resumen semanal.
type WeeklyPayment struct {
	CardName string
	// Last4 son los últimos cuatro dígitos; vacío si no se capturaron.
	Last4          string
	Currency       string
	DueDate        string
	RemainingCents int64
}

// WeeklySummaryNotice son los datos del resumen semanal de un espacio.
type WeeklySummaryNotice struct {
	SpaceName string
	// From y To son la semana resumida, AAAA-MM-DD.
	From            string
	To              string
	Currency        string
	ExpenseCents    int64
	ExpenseCount    int
	IncomeCents     int64
	TopCategories   []WeeklyCategory
	ToIdentifyCount int
	ToIdentifyCents int64
	Upcoming        []WeeklyPayment
	// Link abre el tablero en Konto; vacío si no hay dirección pública configurada.
	Link string
}

// WeeklySummary arma el resumen semanal de los lunes (sección 13.2): los gastos de la semana,
// lo que falta identificar y los próximos pagos de tarjeta.
func WeeklySummary(recipient Recipient, notice WeeklySummaryNotice) Message {
	week := fmt.Sprintf("del %s al %s", FormatDate(notice.From), FormatDate(notice.To))
	paragraphs := []string{
		fmt.Sprintf("Este es el resumen del espacio «%s» de la semana %s.", notice.SpaceName, week),
	}
	details := []detail{
		{Label: "Gastos", Value: FormatMoney(notice.ExpenseCents, notice.Currency) + " en " + plural(notice.ExpenseCount, "movimiento", "movimientos")},
		{Label: "Ingresos", Value: FormatMoney(notice.IncomeCents, notice.Currency)},
	}
	for _, category := range notice.TopCategories {
		details = append(details, detail{Label: category.Name, Value: FormatMoney(category.Cents, notice.Currency)})
	}
	if notice.ToIdentifyCount > 0 {
		details = append(details, detail{
			Label: "Por identificar",
			Value: plural(notice.ToIdentifyCount, "movimiento", "movimientos") + " por " + FormatMoney(notice.ToIdentifyCents, notice.Currency),
		})
	}
	for _, payment := range notice.Upcoming {
		card := payment.CardName
		if payment.Last4 != "" {
			card += " (terminación " + payment.Last4 + ")"
		}
		details = append(details, detail{
			Label: "Pago de " + card,
			Value: FormatMoney(payment.RemainingCents, payment.Currency) + " antes del " + FormatDate(payment.DueDate),
		})
	}
	if len(notice.Upcoming) == 0 {
		paragraphs = append(paragraphs, "No tienes pagos de tarjeta pendientes en las próximas dos semanas.")
	}
	return render(recipient.Email, KindWeeklySummary, content{
		Subject:     fmt.Sprintf("Tu semana en «%s»: %s en gastos", notice.SpaceName, FormatMoney(notice.ExpenseCents, notice.Currency)),
		Greeting:    recipient.greeting(),
		Paragraphs:  paragraphs,
		ActionLabel: "Abrir el tablero",
		ActionURL:   notice.Link,
		Details:     details,
		Closing: []string{
			"Recibes este resumen los lunes por la mañana. Puedes desactivarlo en «Mi cuenta», en «Mis avisos».",
		},
	})
}

// plural escribe un número con su palabra en singular o plural: «1 movimiento», «3 movimientos».
func plural(count int, singular string, many string) string {
	if count == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", count, many)
}

// formatMonthName escribe un mes AAAA-MM como «diciembre de 2026». Si no es un mes, lo devuelve
// tal cual.
func formatMonthName(month string) string {
	var year, number int
	if _, err := fmt.Sscanf(month, "%d-%d", &year, &number); err != nil || number < 1 || number > 12 {
		return month
	}
	return fmt.Sprintf("%s de %d", fullMonthNames[number-1], year)
}

// fullMonthNames son los nombres de los meses para los correos.
var fullMonthNames = [12]string{
	"enero", "febrero", "marzo", "abril", "mayo", "junio",
	"julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre",
}

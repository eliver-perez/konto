package notify

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
)

// detail es un par etiqueta y valor que se muestra en un correo, por ejemplo «Dispositivo:
// Chrome en macOS».
type detail struct {
	Label string
	Value string
}

// content es lo que dice un correo, sin formato. De aquí salen la versión HTML y la de texto,
// para que siempre digan lo mismo.
type content struct {
	// Subject es el asunto.
	Subject string
	// Greeting es el saludo, por ejemplo «Hola, Ana:».
	Greeting string
	// Paragraphs son los párrafos antes del botón.
	Paragraphs []string
	// ActionLabel y ActionURL son el botón principal. Vacíos si el correo no lleva enlace.
	ActionLabel string
	ActionURL   string
	// Details son datos puntuales (dispositivo, dirección IP, fecha).
	Details []detail
	// Closing son los párrafos después del botón y de los datos.
	Closing []string
}

// htmlLayout es la plantilla HTML de todos los correos. Los estilos van en línea porque los
// programas de correo ignoran las hojas de estilo. No carga imágenes ni recursos externos.
var htmlLayout = template.Must(template.New("correo").Parse(`<!DOCTYPE html>
<html lang="es">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Subject}}</title>
</head>
<body style="margin:0;padding:0;background-color:#eef3fb;font-family:'Nunito Sans',-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#10233b;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background-color:#eef3fb;">
<tr>
<td align="center" style="padding:32px 16px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:560px;background-color:#ffffff;border-radius:12px;">
<tr>
<td style="padding:28px 32px 8px 32px;font-size:26px;font-weight:800;letter-spacing:0.5px;color:#06469e;">
Konto
</td>
</tr>
<tr>
<td style="padding:8px 32px 28px 32px;font-size:16px;line-height:1.55;">
<p style="margin:16px 0;">{{.Greeting}}</p>
{{- range .Paragraphs}}
<p style="margin:16px 0;">{{.}}</p>
{{- end}}
{{- if .ActionURL}}
<p style="margin:28px 0;">
<a href="{{.ActionURL}}" style="display:inline-block;padding:12px 24px;background-color:#06469e;color:#ffffff;text-decoration:none;font-weight:700;border-radius:8px;">{{.ActionLabel}}</a>
</p>
<p style="margin:16px 0;font-size:14px;color:#4a5b73;">
Si el botón no funciona, copia y pega esta dirección en tu navegador:<br>
<span style="word-break:break-all;">{{.ActionURL}}</span>
</p>
{{- end}}
{{- if .Details}}
<table role="presentation" cellpadding="0" cellspacing="0" style="margin:20px 0;font-size:15px;">
{{- range .Details}}
<tr>
<td style="padding:4px 16px 4px 0;color:#4a5b73;">{{.Label}}</td>
<td style="padding:4px 0;font-weight:700;">{{.Value}}</td>
</tr>
{{- end}}
</table>
{{- end}}
{{- range .Closing}}
<p style="margin:16px 0;">{{.}}</p>
{{- end}}
</td>
</tr>
<tr>
<td style="padding:16px 32px 24px 32px;border-top:1px solid #dbe5f3;font-size:13px;line-height:1.5;color:#4a5b73;">
Konto — Control claro de tu dinero.<br>
Este es un mensaje automático: no respondas a este correo.
</td>
</tr>
</table>
</td>
</tr>
</table>
</body>
</html>
`))

// render convierte el contenido en un mensaje con sus dos versiones.
func render(to string, kind string, body content) Message {
	var html bytes.Buffer
	if err := htmlLayout.Execute(&html, body); err != nil {
		// La plantilla es fija y el contenido son textos: un error aquí es de programación.
		panic(fmt.Sprintf("correo: la plantilla HTML falló: %v", err))
	}
	return Message{
		To:      to,
		Subject: body.Subject,
		HTML:    html.String(),
		Text:    renderText(body),
		Kind:    kind,
	}
}

// renderText arma la versión de texto simple del correo.
func renderText(body content) string {
	var text strings.Builder
	text.WriteString(body.Greeting)
	text.WriteString("\n\n")
	for _, paragraph := range body.Paragraphs {
		text.WriteString(paragraph)
		text.WriteString("\n\n")
	}
	if body.ActionURL != "" {
		text.WriteString(body.ActionLabel)
		text.WriteString(":\n")
		text.WriteString(body.ActionURL)
		text.WriteString("\n\n")
	}
	if len(body.Details) > 0 {
		for _, item := range body.Details {
			text.WriteString(item.Label)
			text.WriteString(": ")
			text.WriteString(item.Value)
			text.WriteString("\n")
		}
		text.WriteString("\n")
	}
	for _, paragraph := range body.Closing {
		text.WriteString(paragraph)
		text.WriteString("\n\n")
	}
	text.WriteString("--\nKonto — Control claro de tu dinero.\nEste es un mensaje automático: no respondas a este correo.\n")
	return text.String()
}

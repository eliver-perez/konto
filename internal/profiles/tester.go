package profiles

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/eliver-perez/konto/internal/extract"
	"github.com/eliver-perez/konto/internal/files"
	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/statements"
)

// Límites del probador. El texto de cada PDF de prueba vive solo en la memoria de la API, como
// mucho testerTTL y para testerMaxDocuments a la vez; al pasar de ahí se olvida el más viejo.
const (
	testerTTL          = time.Hour
	testerMaxDocuments = 10
)

// tester guarda en memoria el texto de los PDF de prueba, para leerlo de nuevo con cada cambio de
// las reglas sin volver a extraerlo. El PDF no se guarda: se extrae en un temporal que extract
// borra al terminar. busy deja una sola extracción a la vez, porque el OCR ocupa el procesador.
type tester struct {
	options   extract.Options
	documents map[string]testDocument
	busy      chan struct{}
	mutex     sync.Mutex
}

// testDocument es el texto de un PDF de prueba, de quién es y cuándo se olvida.
type testDocument struct {
	userID    string
	fileName  string
	document  extract.Document
	expiresAt time.Time
}

// TestText es lo que devuelve la extracción del probador: el token para leer de nuevo y el texto
// con sus páginas y renglones (el número de renglón es su posición desde 1).
type TestText struct {
	Token     string         `json:"token"`
	FileName  string         `json:"file_name"`
	Method    string         `json:"method"`
	PageCount int            `json:"page_count"`
	Pages     []extract.Page `json:"pages"`
	ExpiresAt time.Time      `json:"expires_at"`
}

// TestInput es una lectura del probador: el texto (por su token), las reglas como están en el
// editor, si son del genérico y la clase de cuenta con que se lee.
type TestInput struct {
	Token       string
	Rules       json.RawMessage
	Generic     bool
	AccountKind string
}

// TestResult es el resultado de leer el texto con unas reglas. Si las reglas tienen problemas no
// hay resultado: Problems dice qué corregir.
type TestResult struct {
	Problems []statements.Problem `json:"problems"`
	Result   *statements.Result   `json:"result"`
}

// errExtractBusy indica que el probador está leyendo otro PDF.
var errExtractBusy = &platform.ConflictError{Message: "El probador está leyendo otro PDF; intenta de nuevo en un momento."}

// ExtractText extrae el texto de un PDF de prueba y lo guarda en memoria para el superadministrador
// que lo subió. El PDF no se escribe en la carpeta de datos ni en la base.
func (service *Service) ExtractText(ctx context.Context, actor platform.Actor, fileName string, pdf []byte) (TestText, error) {
	if err := files.CheckPDF(pdf); err != nil {
		return TestText{}, &platform.ValidationError{Fields: map[string]string{"file": pdfProblem(err)}}
	}
	select {
	case service.tester.busy <- struct{}{}:
		defer func() { <-service.tester.busy }()
	default:
		return TestText{}, errExtractBusy
	}
	extractor, err := extract.New(service.tester.options)
	if err != nil {
		return TestText{}, &platform.ConflictError{Message: "El servidor no tiene los programas para leer PDF (Poppler y Tesseract): " + err.Error()}
	}
	document, err := extractor.Extract(ctx, pdf)
	if err != nil {
		return TestText{}, &platform.ValidationError{Fields: map[string]string{"file": extractProblem(err)}}
	}
	token, err := newToken()
	if err != nil {
		return TestText{}, err
	}
	now := service.clock()
	text := TestText{
		Token:     token,
		FileName:  fileName,
		Method:    document.Method,
		PageCount: len(document.Pages),
		Pages:     document.Pages,
		ExpiresAt: now.Add(testerTTL),
	}
	service.tester.keep(token, testDocument{
		userID:    actor.UserID,
		fileName:  fileName,
		document:  document,
		expiresAt: text.ExpiresAt,
	}, now)
	return text, nil
}

// TestRules lee el texto guardado con unas reglas, sin guardar nada: es el resultado en vivo del
// probador. Si el texto ya se olvidó, hay que volver a subir el PDF.
func (service *Service) TestRules(ctx context.Context, actor platform.Actor, input TestInput) (TestResult, error) {
	now := service.clock()
	document, ok := service.tester.find(input.Token, actor.UserID, now)
	if !ok {
		return TestResult{}, &platform.ConflictError{Message: "El texto del PDF de prueba ya no está en memoria: vuelve a subir el PDF."}
	}
	kind := input.AccountKind
	if !validKind(kind) {
		return TestResult{}, &platform.ValidationError{Fields: map[string]string{
			"account_kind": "Elige si es un estado de cuenta de tarjeta de crédito o de débito.",
		}}
	}
	raw, problem := rulesObject(input.Rules)
	if problem != "" {
		return TestResult{Problems: []statements.Problem{{Field: "", Message: problem}}}, nil
	}
	profile, err := statements.Compile(raw, input.Generic)
	if err != nil {
		return TestResult{Problems: problemsOf(raw, input.Generic)}, nil
	}
	result := statements.Read(document.document, profile, statements.Options{
		AccountKind: kind,
		Today:       now.Format("2006-01-02"),
	})
	return TestResult{Problems: []statements.Problem{}, Result: &result}, nil
}

// ForgetText borra de la memoria el texto de un PDF de prueba, cuando el superadministrador termina.
func (service *Service) ForgetText(actor platform.Actor, token string) {
	service.tester.forget(token, actor.UserID)
}

// keep guarda un texto y olvida los vencidos y, si sobran, los más viejos.
func (store *tester) keep(token string, document testDocument, now time.Time) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.expire(now)
	for len(store.documents) >= testerMaxDocuments {
		oldest := ""
		for key, item := range store.documents {
			if oldest == "" || item.expiresAt.Before(store.documents[oldest].expiresAt) {
				oldest = key
			}
		}
		delete(store.documents, oldest)
	}
	store.documents[token] = document
}

// find devuelve el texto de un token si es del usuario y no ha vencido.
func (store *tester) find(token string, userID string, now time.Time) (testDocument, bool) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.expire(now)
	document, ok := store.documents[token]
	if !ok || document.userID != userID {
		return testDocument{}, false
	}
	return document, true
}

// forget borra el texto de un token del usuario.
func (store *tester) forget(token string, userID string) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if document, ok := store.documents[token]; ok && document.userID == userID {
		delete(store.documents, token)
	}
}

// expire olvida los textos vencidos. Se llama con el candado tomado.
func (store *tester) expire(now time.Time) {
	for key, item := range store.documents {
		if !now.Before(item.expiresAt) {
			delete(store.documents, key)
		}
	}
}

// newToken arma un token aleatorio para un texto del probador.
func newToken() (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", errors.New("perfiles: no se pudo generar el token del probador")
	}
	return hex.EncodeToString(buffer), nil
}

// pdfProblem traduce el resultado de files.CheckPDF a un mensaje para el usuario.
func pdfProblem(err error) string {
	switch {
	case errors.Is(err, files.ErrEmpty):
		return "El archivo está vacío."
	case errors.Is(err, files.ErrTooLarge):
		return "El archivo pasa del tamaño máximo (15 MB)."
	default:
		return "El archivo no es un PDF."
	}
}

// extractProblem traduce un error de la extracción a un mensaje para el usuario.
func extractProblem(err error) string {
	switch {
	case errors.Is(err, extract.ErrTooManyPages):
		return "El PDF tiene demasiadas páginas (máximo 30)."
	case errors.Is(err, extract.ErrTimeout):
		return "Se acabó el tiempo para leer el PDF."
	case errors.Is(err, extract.ErrNoText):
		return "No se encontró texto en el PDF, ni con OCR."
	case errors.Is(err, extract.ErrPassword):
		return "El PDF está protegido con contraseña: quítasela antes de probarlo."
	default:
		return "No se pudo leer el PDF: puede estar dañado o protegido con contraseña."
	}
}

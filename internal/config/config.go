// Package config lee la configuración de Konto desde variables de entorno y archivos .env, y
// la valida al arrancar: el programa se niega a iniciar con una configuración incompleta o
// insegura, y dice con claridad qué falta.
//
// Las variables están documentadas en deploy/config.env.example y deploy/owner.env.example.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Entornos admitidos en KONTO_ENV.
const (
	EnvDev  = "dev"
	EnvTest = "test"
	EnvProd = "prod"
)

// DataKeySize es el tamaño en bytes de la llave maestra de cifrado (AES-256).
const DataKeySize = 32

// defaultSMTPPort es el puerto de envío de correo cuando no se indica otro (STARTTLS).
const defaultSMTPPort = 587

// SMTP es la configuración del servidor de correo saliente.
type SMTP struct {
	// Host es el servidor SMTP. Vacío significa que no hay envío por SMTP configurado.
	Host string
	// Port es el puerto: 587 (STARTTLS) o 465 (TLS directo).
	Port int
	// User y Password son las credenciales. Van juntas o no van.
	User     string
	Password string
	// From es la dirección del remitente, por ejemplo «Konto <avisos@sicrat.com>».
	From string
	// LocalPlaintext permite hablarle sin cifrar a un servidor que no ofrece STARTTLS. Solo
	// se activa en desarrollo y con un servidor de la propia máquina (localhost, 127.0.0.1 o
	// ::1), para probar con un servidor SMTP local (D-050). En test y prod siempre es false.
	LocalPlaintext bool
}

// Config es la configuración completa del programa.
type Config struct {
	// Env es el entorno: dev (la Mac), test o prod (el VPS).
	Env string
	// PublicURL es la dirección con la que los usuarios abren Konto, sin diagonal final, por
	// ejemplo https://konto.sicrat.com. Con ella se arman los enlaces de los correos y se
	// comprueba el origen de las peticiones.
	PublicURL string
	// Listen es la dirección local donde escucha la API.
	Listen string
	// DatabaseURL es la conexión del rol de la aplicación (sujeto a seguridad por fila).
	DatabaseURL string
	// OwnerDatabaseURL es la conexión del rol dueño: migraciones, administración y
	// mantenimiento. La API y el worker no la usan.
	OwnerDatabaseURL string
	// DataDir es la carpeta de datos (archivos subidos, cifrados).
	DataDir string
	// DataKey es la llave maestra de cifrado, ya decodificada (32 bytes).
	DataKey []byte
	// SMTP es el servidor de correo saliente.
	SMTP SMTP
	// MailDir es la carpeta donde, solo en desarrollo, se escriben los correos en lugar de
	// enviarlos.
	MailDir string
	// TrustedProxies son las direcciones desde las que se acepta el encabezado
	// X-Forwarded-For. Normalmente solo 127.0.0.1 (Nginx en la misma máquina).
	TrustedProxies []netip.Prefix
	// Pdftotext, Pdftoppm y Tesseract son las rutas de los ejecutables para leer PDF. Se
	// usan a partir de la etapa de importación.
	Pdftotext string
	Pdftoppm  string
	Tesseract string
}

// Load lee y valida la configuración. getenv es la función que devuelve el valor de una
// variable (ver Lookup).
//
// Aquí se valida la forma de cada valor presente. Qué variables son obligatorias depende del
// subcomando: eso lo comprueban RequireAPI, RequireWorker, RequireOwner y RequireMigrate.
func Load(getenv func(string) string) (*Config, error) {
	get := func(name string) string { return strings.TrimSpace(getenv(name)) }

	config := &Config{
		Env:              get("KONTO_ENV"),
		Listen:           get("KONTO_LISTEN"),
		DatabaseURL:      get("KONTO_DATABASE_URL"),
		OwnerDatabaseURL: get("KONTO_OWNER_DATABASE_URL"),
		DataDir:          get("KONTO_DATA_DIR"),
		MailDir:          get("KONTO_MAIL_DIR"),
		Pdftotext:        get("KONTO_PDFTOTEXT"),
		Pdftoppm:         get("KONTO_PDFTOPPM"),
		Tesseract:        get("KONTO_TESSERACT"),
	}

	switch config.Env {
	case EnvDev, EnvTest, EnvProd:
	case "":
		return nil, errors.New("falta KONTO_ENV (dev, test o prod)")
	default:
		return nil, fmt.Errorf("KONTO_ENV debe ser dev, test o prod, y vale %q", config.Env)
	}

	publicURL, err := parsePublicURL(get("KONTO_PUBLIC_URL"), config.Env)
	if err != nil {
		return nil, err
	}
	config.PublicURL = publicURL

	if config.Listen != "" {
		if err := checkListen(config.Listen, config.Env); err != nil {
			return nil, err
		}
	}
	if err := checkDatabaseURL("KONTO_DATABASE_URL", config.DatabaseURL); err != nil {
		return nil, err
	}
	if err := checkDatabaseURL("KONTO_OWNER_DATABASE_URL", config.OwnerDatabaseURL); err != nil {
		return nil, err
	}
	if config.DataDir != "" && !filepath.IsAbs(config.DataDir) {
		return nil, fmt.Errorf("KONTO_DATA_DIR debe ser una ruta absoluta, y vale %q", config.DataDir)
	}

	dataKey, err := parseDataKey(get("KONTO_DATA_KEY"))
	if err != nil {
		return nil, err
	}
	config.DataKey = dataKey

	smtp, err := parseSMTP(get)
	if err != nil {
		return nil, err
	}
	smtp.LocalPlaintext = config.Env == EnvDev && isLoopbackHost(smtp.Host)
	config.SMTP = smtp

	if config.MailDir != "" {
		if config.Env != EnvDev {
			return nil, errors.New("KONTO_MAIL_DIR solo se admite con KONTO_ENV=dev: en test y prod los correos se envían por SMTP")
		}
		if !filepath.IsAbs(config.MailDir) {
			return nil, fmt.Errorf("KONTO_MAIL_DIR debe ser una ruta absoluta, y vale %q", config.MailDir)
		}
	}

	proxies, err := parseProxies(get("KONTO_TRUSTED_PROXIES"))
	if err != nil {
		return nil, err
	}
	config.TrustedProxies = proxies

	return config, nil
}

// IsDev dice si el programa corre en la Mac de desarrollo.
func (config *Config) IsDev() bool {
	return config.Env == EnvDev
}

// ProxyWithoutTrust dice si la configuración parece estar detrás de un proxy que no se
// declaró: fuera de desarrollo, la API escucha en una dirección local (el tráfico de internet
// le llega por Nginx) y KONTO_TRUSTED_PROXIES está vacío. Así todos los usuarios se verían con
// la dirección del proxy y compartirían el límite de intentos por IP: un solo atacante podría
// bloquear el acceso de todos. La API lo avisa al arrancar (D-056).
func (config *Config) ProxyWithoutTrust() bool {
	if config.IsDev() || len(config.TrustedProxies) > 0 {
		return false
	}
	host, _, err := net.SplitHostPort(config.Listen)
	if err != nil {
		return false
	}
	return isLoopbackHost(host)
}

// SecureCookies dice si las cookies llevan el atributo Secure. Fuera de desarrollo siempre:
// en test y prod todo el tráfico llega por HTTPS.
func (config *Config) SecureCookies() bool {
	return config.Env != EnvDev
}

// RequireAPI comprueba lo que necesita «konto api».
func (config *Config) RequireAPI() error {
	return config.require(map[string]bool{
		"KONTO_PUBLIC_URL":   config.PublicURL != "",
		"KONTO_LISTEN":       config.Listen != "",
		"KONTO_DATABASE_URL": config.DatabaseURL != "",
		"KONTO_DATA_DIR":     config.DataDir != "",
		"KONTO_DATA_KEY":     len(config.DataKey) == DataKeySize,
	})
}

// RequireWorker comprueba lo que necesita «konto worker»: la conexión de la aplicación, la
// llave maestra (con ella descifra los correos de la cola, D-030, y los PDF subidos) y la
// carpeta de datos, donde están los PDF de las importaciones. No exige el servidor de correo:
// sin él, el worker arranca y deja los correos pendientes (D-048).
func (config *Config) RequireWorker() error {
	return config.require(map[string]bool{
		"KONTO_DATABASE_URL": config.DatabaseURL != "",
		"KONTO_DATA_DIR":     config.DataDir != "",
		"KONTO_DATA_KEY":     len(config.DataKey) == DataKeySize,
	})
}

// Formas de entregar el correo (MailDelivery).
const (
	// DeliverySMTP: por el servidor SMTP de KONTO_SMTP_*.
	DeliverySMTP = "smtp"
	// DeliveryFolder: en la carpeta de desarrollo, KONTO_MAIL_DIR (solo en dev).
	DeliveryFolder = "folder"
	// DeliveryNone: no hay a dónde entregarlo; los correos esperan en la cola (D-048).
	DeliveryNone = "none"
)

// MailDelivery dice cómo se entrega el correo con esta configuración: por SMTP si hay
// servidor; si no, en la carpeta de desarrollo si está definida; si no, de ninguna forma.
func (config *Config) MailDelivery() string {
	switch {
	case config.SMTP.Host != "":
		return DeliverySMTP
	case config.MailDir != "":
		return DeliveryFolder
	default:
		return DeliveryNone
	}
}

// RequireOwner comprueba lo que necesitan «konto admin» y «konto maintenance»: la conexión
// del rol dueño.
func (config *Config) RequireOwner() error {
	return config.require(map[string]bool{
		"KONTO_OWNER_DATABASE_URL": config.OwnerDatabaseURL != "",
	})
}

// RequireMigrate comprueba lo que necesita «konto migrate»: la conexión del rol dueño y la de
// la aplicación, de la que sale el nombre del rol que recibe los permisos.
func (config *Config) RequireMigrate() error {
	return config.require(map[string]bool{
		"KONTO_OWNER_DATABASE_URL": config.OwnerDatabaseURL != "",
		"KONTO_DATABASE_URL":       config.DatabaseURL != "",
	})
}

// RequireDataKey comprueba que esté la llave maestra. La necesitan los comandos que dejan
// correo en la cola, porque se guarda cifrado con ella (por ejemplo, «konto admin reset-2fa»).
func (config *Config) RequireDataKey() error {
	return config.require(map[string]bool{
		"KONTO_DATA_KEY": len(config.DataKey) == DataKeySize,
	})
}

// RequirePublicURL comprueba que esté la dirección pública. La necesitan los comandos que
// arman enlaces (por ejemplo, la invitación del primer superadministrador).
func (config *Config) RequirePublicURL() error {
	return config.require(map[string]bool{
		"KONTO_PUBLIC_URL": config.PublicURL != "",
	})
}

// require devuelve un error que lista, en orden alfabético, las variables que faltan.
func (config *Config) require(present map[string]bool) error {
	var missing []string
	for name, ok := range present {
		if !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	if len(missing) == 1 {
		return fmt.Errorf("falta la variable %s", missing[0])
	}
	return fmt.Errorf("faltan las variables %s", strings.Join(missing, ", "))
}

// parsePublicURL valida KONTO_PUBLIC_URL y la devuelve sin diagonal final. Fuera de
// desarrollo exige HTTPS: las cookies de sesión llevan Secure y no viajarían por HTTP.
func parsePublicURL(value string, env string) (string, error) {
	if value == "" {
		return "", nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("KONTO_PUBLIC_URL debe ser una dirección completa (por ejemplo https://konto.sicrat.com), y vale %q", value)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", fmt.Errorf("KONTO_PUBLIC_URL debe empezar con https://, y vale %q", value)
	}
	if parsed.Scheme == "http" && env != EnvDev {
		return "", fmt.Errorf("KONTO_PUBLIC_URL debe usar https fuera de desarrollo, y vale %q", value)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return "", fmt.Errorf("KONTO_PUBLIC_URL debe traer solo el esquema y el dominio, sin ruta ni parámetros, y vale %q", value)
	}
	return parsed.Scheme + "://" + parsed.Host, nil
}

// checkListen valida KONTO_LISTEN. En test y prod exige una dirección de la propia máquina:
// Konto no cifra el tráfico, quien lo expone a internet es Nginx con HTTPS.
func checkListen(listen string, env string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("KONTO_LISTEN debe tener la forma 127.0.0.1:8720, y vale %q", listen)
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("KONTO_LISTEN tiene un puerto inválido: %q", port)
	}
	if env == EnvDev {
		return nil
	}
	address, err := netip.ParseAddr(host)
	if err != nil || !address.IsLoopback() {
		return fmt.Errorf("KONTO_LISTEN debe ser una dirección de la propia máquina (127.0.0.1) fuera de desarrollo, y vale %q", host)
	}
	return nil
}

// checkDatabaseURL valida la forma de una cadena de conexión a PostgreSQL. El mensaje de
// error nunca repite el valor, porque trae la contraseña.
func checkDatabaseURL(name string, value string) error {
	if value == "" {
		return nil
	}
	invalid := fmt.Errorf("%s no es una cadena de conexión válida: debe tener la forma postgres://usuario:contraseña@host:puerto/base", name)
	parsed, err := url.Parse(value)
	if err != nil {
		return invalid
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return invalid
	}
	if parsed.User == nil || parsed.User.Username() == "" || parsed.Host == "" || strings.Trim(parsed.Path, "/") == "" {
		return invalid
	}
	return nil
}

// parseDataKey decodifica KONTO_DATA_KEY, que debe ser base64 de exactamente 32 bytes. El
// mensaje de error nunca repite el valor.
func parseDataKey(value string) ([]byte, error) {
	if value == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, errors.New("KONTO_DATA_KEY no es base64 válido (se genera con: openssl rand -base64 32)")
	}
	if len(key) != DataKeySize {
		return nil, fmt.Errorf("KONTO_DATA_KEY debe tener %d bytes y tiene %d (se genera con: openssl rand -base64 32)", DataKeySize, len(key))
	}
	return key, nil
}

// isLoopbackHost dice si un servidor es la propia máquina: localhost o una dirección de
// loopback. No consulta el DNS.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	address, err := netip.ParseAddr(host)
	return err == nil && address.IsLoopback()
}

// parseSMTP lee las variables KONTO_SMTP_*. Si no hay servidor, las demás se ignoran.
func parseSMTP(get func(string) string) (SMTP, error) {
	smtp := SMTP{
		Host:     get("KONTO_SMTP_HOST"),
		User:     get("KONTO_SMTP_USER"),
		Password: get("KONTO_SMTP_PASSWORD"),
		From:     get("KONTO_SMTP_FROM"),
	}
	if smtp.Host == "" {
		return SMTP{}, nil
	}

	smtp.Port = defaultSMTPPort
	if text := get("KONTO_SMTP_PORT"); text != "" {
		port, err := strconv.Atoi(text)
		if err != nil || port < 1 || port > 65535 {
			return SMTP{}, fmt.Errorf("KONTO_SMTP_PORT debe ser un puerto entre 1 y 65535, y vale %q", text)
		}
		smtp.Port = port
	}
	if smtp.From == "" {
		return SMTP{}, errors.New("falta KONTO_SMTP_FROM (la dirección del remitente de los correos)")
	}
	if _, err := mail.ParseAddress(smtp.From); err != nil {
		return SMTP{}, fmt.Errorf("KONTO_SMTP_FROM no es una dirección de correo válida: %q", smtp.From)
	}
	if (smtp.User == "") != (smtp.Password == "") {
		return SMTP{}, errors.New("KONTO_SMTP_USER y KONTO_SMTP_PASSWORD van juntas: define las dos o ninguna")
	}
	return smtp, nil
}

// parseProxies lee KONTO_TRUSTED_PROXIES: direcciones o rangos separados por comas.
func parseProxies(value string) ([]netip.Prefix, error) {
	var proxies []netip.Prefix
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(part); err == nil {
			proxies = append(proxies, prefix.Masked())
			continue
		}
		address, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("KONTO_TRUSTED_PROXIES trae una dirección inválida: %q", part)
		}
		proxies = append(proxies, netip.PrefixFrom(address, address.BitLen()))
	}
	return proxies, nil
}

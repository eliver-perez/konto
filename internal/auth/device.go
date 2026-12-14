package auth

import (
	"fmt"
	"net/netip"
	"strings"
)

// maxUserAgentLength recorta el encabezado User-Agent antes de guardarlo: lo manda el
// navegador y podría ser enorme.
const maxUserAgentLength = 400

// truncateUserAgent recorta el User-Agent al tamaño que se guarda.
func truncateUserAgent(userAgent string) string {
	userAgent = strings.TrimSpace(userAgent)
	if len(userAgent) > maxUserAgentLength {
		return userAgent[:maxUserAgentLength]
	}
	return userAgent
}

// DeviceLabel convierte un User-Agent en una descripción corta para el usuario, por ejemplo
// «Chrome en macOS». Es solo una ayuda para reconocer sus sesiones y dispositivos: no se usa
// para ninguna decisión de seguridad.
func DeviceLabel(userAgent string) string {
	browser := browserName(userAgent)
	system := systemName(userAgent)
	switch {
	case browser != "" && system != "":
		return browser + " en " + system
	case browser != "":
		return browser
	case system != "":
		return "Navegador en " + system
	default:
		return "Dispositivo desconocido"
	}
}

// browserName reconoce el navegador. El orden importa: casi todos los navegadores incluyen
// «Chrome» y «Safari» en su User-Agent, así que primero se buscan los más específicos.
func browserName(userAgent string) string {
	switch {
	case strings.Contains(userAgent, "Edg/"), strings.Contains(userAgent, "EdgiOS/"), strings.Contains(userAgent, "EdgA/"):
		return "Edge"
	case strings.Contains(userAgent, "OPR/"), strings.Contains(userAgent, "Opera"):
		return "Opera"
	case strings.Contains(userAgent, "SamsungBrowser/"):
		return "Samsung Internet"
	case strings.Contains(userAgent, "Firefox/"), strings.Contains(userAgent, "FxiOS/"):
		return "Firefox"
	case strings.Contains(userAgent, "Chrome/"), strings.Contains(userAgent, "CriOS/"):
		return "Chrome"
	case strings.Contains(userAgent, "Safari/"):
		return "Safari"
	case strings.HasPrefix(userAgent, "curl/"):
		return "curl"
	default:
		return ""
	}
}

// systemName reconoce el sistema operativo o el tipo de dispositivo.
func systemName(userAgent string) string {
	switch {
	case strings.Contains(userAgent, "iPhone"):
		return "iPhone"
	case strings.Contains(userAgent, "iPad"):
		return "iPad"
	case strings.Contains(userAgent, "Android"):
		return "Android"
	case strings.Contains(userAgent, "Windows"):
		return "Windows"
	case strings.Contains(userAgent, "CrOS"):
		return "ChromeOS"
	case strings.Contains(userAgent, "Macintosh"), strings.Contains(userAgent, "Mac OS X"):
		return "macOS"
	case strings.Contains(userAgent, "Linux"):
		return "Linux"
	default:
		return ""
	}
}

// ApproximateIP devuelve la dirección IP sin su parte final, que es como se le muestra al
// usuario en sus sesiones (sección 5.2: «IP aproximada»): 189.203.45.x en IPv4, y los
// primeros 48 bits en IPv6.
func ApproximateIP(address netip.Addr) string {
	if !address.IsValid() {
		return ""
	}
	address = address.Unmap()
	if address.Is4() {
		octets := address.As4()
		return fmt.Sprintf("%d.%d.%d.x", octets[0], octets[1], octets[2])
	}
	prefix, err := address.Prefix(48)
	if err != nil {
		return ""
	}
	return prefix.Addr().String() + "/48"
}

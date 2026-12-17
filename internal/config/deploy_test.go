package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// deployEnvironment son los valores que cada entorno del VPS debe tener en los archivos que
// arma deploy/render.sh (sección 3.3 de la especificación).
type deployEnvironment struct {
	name   string
	label  string
	domain string
	port   string
}

// deployEnvironments son los dos entornos del VPS.
var deployEnvironments = []deployEnvironment{
	{name: "test", label: "pruebas", domain: "konto-test.sicrat.com", port: "8720"},
	{name: "prod", label: "producción", domain: "konto.sicrat.com", port: "8721"},
}

// renderDeploy corre deploy/render.sh para un entorno en una carpeta temporal y devuelve la
// carpeta. Es el mismo script con el que scripts/build.sh arma el paquete para el VPS.
func renderDeploy(t *testing.T, environment string) string {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no hay bash para correr deploy/render.sh")
	}
	dir := filepath.Join(t.TempDir(), environment)
	output, err := exec.Command("bash", filepath.Join("..", "..", "deploy", "render.sh"), environment, dir).CombinedOutput()
	if err != nil {
		t.Fatalf("deploy/render.sh %s falló: %v\n%s", environment, err, output)
	}
	return dir
}

// renderedFiles lee todos los archivos que dejó deploy/render.sh, por ruta relativa.
func renderedFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(relative)] = string(content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// settingLines devuelve las líneas que no son comentario ni están vacías: lo que de verdad lee
// systemd, Nginx o el shell. Los comentarios sí pueden mencionar al otro entorno.
func settingLines(content string) []string {
	var lines []string
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lines = append(lines, trimmed)
	}
	return lines
}

// TestDeployRender comprueba los archivos de cada entorno que arma deploy/render.sh: están
// todos, no queda ninguna marca sin valor, cada uno apunta solo a lo suyo (usuario, carpetas,
// puerto, dominio y zonas de Nginx) y pruebas y producción son iguales en todo lo demás, en
// particular en el endurecimiento de systemd y en los límites de Nginx (D-086).
func TestDeployRender(t *testing.T) {
	want := []string{
		"config.env.example",
		"owner.env.example",
		"systemd/konto-ENV-api.service",
		"systemd/konto-ENV-backup.service",
		"systemd/konto-ENV-backup.timer",
		"systemd/konto-ENV-maintenance.service",
		"systemd/konto-ENV-maintenance.timer",
		"systemd/konto-ENV-worker.service",
	}
	normalized := make(map[string]map[string][]string)
	for _, environment := range deployEnvironments {
		files := renderedFiles(t, renderDeploy(t, environment.name))
		other := deployEnvironments[0]
		if environment.name == other.name {
			other = deployEnvironments[1]
		}

		expected := []string{"konto-" + environment.name, "nginx/" + environment.domain + ".conf"}
		for _, name := range want {
			expected = append(expected, strings.ReplaceAll(name, "ENV", environment.name))
		}
		sort.Strings(expected)
		var got []string
		for name := range files {
			got = append(got, name)
		}
		sort.Strings(got)
		if strings.Join(got, ",") != strings.Join(expected, ",") {
			t.Fatalf("%s: render.sh dejó %v y se esperaban %v", environment.name, got, expected)
		}

		// Valores del otro entorno que no deben aparecer en ninguna línea de configuración.
		forbidden := []string{
			"konto-" + other.name,
			"konto_" + other.name,
			"_app_" + other.name,
			"_owner_" + other.name,
			"/srv/konto/" + other.name,
			"127.0.0.1:" + other.port,
			"(" + other.label + ")",
		}
		if other.name == "prod" {
			// konto.sicrat.com es parte de konto-test.sicrat.com: se busca completo.
			forbidden = append(forbidden, " konto.sicrat.com", "/konto.sicrat.com", "//konto.sicrat.com")
		} else {
			forbidden = append(forbidden, other.domain)
		}
		normalized[environment.name] = make(map[string][]string)
		for name, content := range files {
			if match := regexp.MustCompile(`@[A-Z_]+@`).FindString(content); match != "" {
				t.Errorf("%s/%s: quedó la marca %s sin valor", environment.name, name, match)
			}
			lines := settingLines(content)
			for _, line := range lines {
				for _, value := range forbidden {
					if strings.Contains(line, value) {
						t.Errorf("%s/%s: la línea %q es del otro entorno (%s)", environment.name, name, line, value)
					}
				}
			}
			// Para comparar los dos entornos, los valores propios se cambian por marcas.
			replacer := strings.NewReplacer(
				environment.domain, "DOMAIN",
				"127.0.0.1:"+environment.port, "127.0.0.1:PORT",
				"("+environment.label+")", "(LABEL)",
				"konto-"+environment.name, "konto-ENV",
				"konto_"+environment.name, "konto_ENV",
				"konto_app_"+environment.name, "konto_app_ENV",
				"konto_owner_"+environment.name, "konto_owner_ENV",
				"/srv/konto/"+environment.name, "/srv/konto/ENV",
				"KONTO_ENV="+environment.name, "KONTO_ENV=ENV",
			)
			key := replacer.Replace(name)
			var comparable []string
			for _, line := range lines {
				if strings.HasPrefix(line, "OnCalendar=") {
					continue
				}
				comparable = append(comparable, replacer.Replace(line))
			}
			normalized[environment.name][key] = comparable
		}

		checkDeployEnvironment(t, environment, files)
	}

	test, prod := normalized["test"], normalized["prod"]
	for name, lines := range test {
		if strings.Join(lines, "\n") != strings.Join(prod[name], "\n") {
			t.Errorf("%s: pruebas y producción deben ser iguales salvo los valores del entorno y la hora de los temporizadores", name)
		}
	}
}

// checkDeployEnvironment revisa los valores propios de un entorno en sus archivos.
func checkDeployEnvironment(t *testing.T, environment deployEnvironment, files map[string]string) {
	t.Helper()
	home := "/srv/konto/" + environment.name

	wrapper := files["konto-"+environment.name]
	if !strings.HasPrefix(wrapper, "#!/bin/sh\n") || !strings.Contains(wrapper, "KONTO_HOME="+home+"\n") {
		t.Errorf("%s: la envoltura debe usar %s", environment.name, home)
	}

	for name, content := range files {
		if !strings.HasPrefix(name, "systemd/") || !strings.HasSuffix(name, ".service") {
			continue
		}
		for _, line := range settingLines(content) {
			for _, path := range regexp.MustCompile(`/srv/konto/[^\s/]+`).FindAllString(line, -1) {
				if path != home {
					t.Errorf("%s/%s: la ruta %s no es del entorno", environment.name, name, path)
				}
			}
		}
		if strings.HasSuffix(name, "-api.service") || strings.HasSuffix(name, "-worker.service") {
			if !strings.Contains(content, "\nUser=konto-"+environment.name+"\n") ||
				!strings.Contains(content, "\nEnvironmentFile="+home+"/shared/config.env\n") ||
				strings.Contains(content, "owner.env\n") {
				t.Errorf("%s/%s: la API y el worker corren como konto-%s, leen config.env y nunca owner.env", environment.name, name, environment.name)
			}
		}
		if !strings.Contains(content, "\nDescription=Konto ("+environment.label+"): ") {
			t.Errorf("%s/%s: la descripción debe decir el entorno", environment.name, name)
		}
	}

	site := files["nginx/"+environment.domain+".conf"]
	for _, want := range []string{
		"server_name " + environment.domain + ";",
		"ssl_certificate /etc/letsencrypt/live/" + environment.domain + "/fullchain.pem;",
		"client_max_body_size 20m;",
		"proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;",
		"limit_req_zone $binary_remote_addr zone=konto_" + environment.name + "_access:10m rate=10r/m;",
		"limit_req_zone $binary_remote_addr zone=konto_" + environment.name + "_api:10m rate=20r/s;",
	} {
		if !strings.Contains(site, want) {
			t.Errorf("%s: al sitio de Nginx le falta %q", environment.name, want)
		}
	}
	for _, line := range settingLines(site) {
		if strings.HasPrefix(line, "proxy_pass ") && line != "proxy_pass http://127.0.0.1:"+environment.port+";" {
			t.Errorf("%s: %q no apunta al puerto del entorno (%s)", environment.name, line, environment.port)
		}
	}
}

// TestDeployExamplesLoad comprueba que los ejemplos de configuración de cada entorno son
// configuración válida con solo cambiar los CAMBIAR, con los valores de ese entorno (sección
// 3.3), que arrancan sin servidor de correo (D-048) y que documentan todas las variables que lee
// el binario.
func TestDeployExamplesLoad(t *testing.T) {
	for _, environment := range deployEnvironments {
		dir := renderDeploy(t, environment.name)
		values := make(map[string]string)
		var documented strings.Builder
		for _, name := range []string{"config.env.example", "owner.env.example"} {
			content, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			documented.Write(content)
			parsed, err := ParseEnvFile(string(content))
			if err != nil {
				t.Fatalf("%s/%s no tiene el formato de EnvironmentFile: %v", environment.name, name, err)
			}
			for key, value := range parsed {
				values[key] = value
			}
		}
		// Lo que el propietario cambia al instalar.
		for key, value := range values {
			if strings.Contains(value, "CAMBIAR") {
				values[key] = strings.ReplaceAll(value, "CAMBIAR", "secreto")
			}
		}
		values["KONTO_DATA_KEY"] = validKey

		loaded, err := Load(getenvFrom(values))
		if err != nil {
			t.Fatalf("los ejemplos de %s no cargan: %v", environment.name, err)
		}
		if loaded.Env != environment.name || loaded.IsDev() || !loaded.SecureCookies() {
			t.Errorf("los ejemplos de %s cargaron como %q", environment.name, loaded.Env)
		}
		if loaded.PublicURL != "https://"+environment.domain || loaded.Listen != "127.0.0.1:"+environment.port {
			t.Errorf("%s: dirección pública %q y local %q", environment.name, loaded.PublicURL, loaded.Listen)
		}
		database := "@127.0.0.1:5432/konto_" + environment.name
		if !strings.HasPrefix(loaded.DatabaseURL, "postgres://konto_app_"+environment.name+":") ||
			!strings.HasSuffix(loaded.DatabaseURL, database) ||
			!strings.HasPrefix(loaded.OwnerDatabaseURL, "postgres://konto_owner_"+environment.name+":") ||
			!strings.HasSuffix(loaded.OwnerDatabaseURL, database) {
			t.Errorf("%s: las conexiones deben ser a konto_%s con sus roles propios", environment.name, environment.name)
		}
		if loaded.DataDir != "/srv/konto/"+environment.name+"/data" || loaded.MailDir != "" {
			t.Errorf("%s: carpeta de datos %q y de correos %q", environment.name, loaded.DataDir, loaded.MailDir)
		}
		if got := loaded.MailDelivery(); got != DeliveryNone {
			t.Errorf("%s: el primer despliegue va sin servidor de correo y cargó con entrega %q", environment.name, got)
		}
		for _, check := range []func() error{loaded.RequireAPI, loaded.RequireWorker, loaded.RequireOwner} {
			if err := check(); err != nil {
				t.Errorf("%s: con los ejemplos falta configuración: %v", environment.name, err)
			}
		}
		if len(loaded.TrustedProxies) != 1 || loaded.TrustedProxies[0].String() != "127.0.0.1/32" {
			t.Errorf("%s: KONTO_TRUSTED_PROXIES debe listar solo a Nginx (127.0.0.1) y quedó %v", environment.name, loaded.TrustedProxies)
		}
		if loaded.ProxyWithoutTrust() {
			t.Errorf("%s: la API avisaría que falta declarar el proxy", environment.name)
		}

		// Cada variable que lee el binario está documentada en algún ejemplo.
		source, err := os.ReadFile("config.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range regexp.MustCompile(`get\("(KONTO_[A-Z_]+)"\)`).FindAllStringSubmatch(string(source), -1) {
			if !strings.Contains(documented.String(), match[1]) {
				t.Errorf("la variable %s no está documentada en deploy/config.env.example ni en owner.env.example", match[1])
			}
		}
	}
}

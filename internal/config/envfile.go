package config

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// envNamePattern es la forma admitida del nombre de una variable en un archivo .env.
var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ParseEnvFile interpreta el contenido de un archivo .env y devuelve sus variables.
//
// El formato es el mismo que entiende systemd en EnvironmentFile, para que un solo archivo
// sirva tanto al servicio como a los comandos que se corren a mano:
//
//   - una variable por línea, con la forma NOMBRE=valor;
//   - las líneas vacías y las que empiezan con # o ; se ignoran;
//   - el valor puede ir entre comillas simples o dobles, que se quitan;
//   - no hay sustitución de variables ni secuencias de escape.
//
// Los mensajes de error dicen el número de línea pero nunca repiten su contenido, porque
// estos archivos traen contraseñas y llaves.
func ParseEnvFile(content string) (map[string]string, error) {
	values := make(map[string]string)
	scanner := bufio.NewScanner(strings.NewReader(content))
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		name, value, found := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !found || !envNamePattern.MatchString(name) {
			return nil, fmt.Errorf("línea %d: se esperaba NOMBRE=valor", lineNumber)
		}
		values[name] = unquote(strings.TrimSpace(value))
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("no se pudo leer el contenido: %w", err)
	}
	return values, nil
}

// unquote quita las comillas que envuelven un valor, si son del mismo tipo en ambos extremos.
func unquote(value string) string {
	if len(value) >= 2 {
		first, last := value[0], value[len(value)-1]
		if (first == '"' || first == '\'') && first == last {
			return value[1 : len(value)-1]
		}
	}
	return value
}

// Lookup arma la función con la que se lee la configuración: primero busca en el entorno real
// del proceso y, si la variable no está ahí, en los archivos .env indicados.
//
// El entorno real gana siempre, para que systemd o un script puedan imponer un valor. Entre
// archivos gana el último que define la variable. environ es os.LookupEnv en el programa y
// una función propia en las pruebas.
func Lookup(environ func(string) (string, bool), files []string) (func(string) string, error) {
	fromFiles := make(map[string]string)
	for _, path := range files {
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("no se pudo leer el archivo de configuración %s: %w", path, err)
		}
		values, err := ParseEnvFile(string(content))
		if err != nil {
			return nil, fmt.Errorf("archivo de configuración %s: %w", path, err)
		}
		for name, value := range values {
			fromFiles[name] = value
		}
	}
	return func(name string) string {
		if value, found := environ(name); found {
			return value
		}
		return fromFiles[name]
	}, nil
}

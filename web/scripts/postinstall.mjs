// Se ejecuta solo después de «npm install» y «npm ci».
//
// Deja un archivo go.mod dentro de node_modules. Con él, las herramientas de Go (go build,
// go vet, go test con el patrón ./...) tratan esa carpeta como otro módulo y no entran a
// ella: algunos paquetes de npm traen archivos .go que no son parte de Konto.

import { existsSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const webDirectory = dirname(dirname(fileURLToPath(import.meta.url)));
const modulesDirectory = join(webDirectory, "node_modules");

if (existsSync(modulesDirectory)) {
  writeFileSync(
    join(modulesDirectory, "go.mod"),
    "// Archivo generado por web/scripts/postinstall.mjs: hace que Go ignore esta carpeta.\nmodule konto.invalid/node_modules\n",
  );
}

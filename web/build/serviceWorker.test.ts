// Pruebas del service worker de la PWA (D-054): la lista de archivos que arma el complemento
// de Vite y el comportamiento del service worker ya compilado, corrido en un contexto aislado
// con un caché y una red de mentira. Lo esencial: nunca toca /api/ ni guarda respuestas.

import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { runInNewContext } from "node:vm";

import { describe, expect, it, vi } from "vitest";

import { PUBLIC_SHELL_FILES, renderServiceWorker, shellFiles } from "./serviceWorker";

const template = readFileSync(resolve(__dirname, "../serviceWorker/sw.js"), "utf8");
const origin = "https://konto.test";

/** Petición mínima: lo único que mira el service worker. */
type FakeRequest = { url: string; method: string; mode: string };

/** Evento de mentira con lo que usa el service worker. */
type FakeEvent = {
  request?: FakeRequest;
  waitUntil: (promise: Promise<unknown>) => void;
  respondWith: (response: Promise<Response>) => void;
};

/**
 * Petición del contexto aislado. En el navegador, el service worker resuelve las rutas
 * relativas contra su propia dirección; el Request de Node exige direcciones completas.
 */
class ScopedRequest extends Request {
  constructor(input: string, init?: RequestInit) {
    super(new URL(input, origin), init);
  }
}

/** Ruta de una petición o de una dirección, para usarla como llave del caché de mentira. */
function pathOf(target: string | FakeRequest | Request): string {
  const url = typeof target === "string" ? target : target.url;
  return new URL(url, origin).pathname;
}

/**
 * Carga el service worker compilado con la lista indicada en un contexto aislado. Devuelve
 * los manejadores que registró, los cachés y la red de mentira.
 */
function loadServiceWorker(files: string[]) {
  const handlers = new Map<string, (event: FakeEvent) => void>();
  const stores = new Map<string, Map<string, Response>>();
  const network = vi.fn<(request: FakeRequest | Request) => Promise<Response>>();
  const caches = {
    open: async (name: string) => {
      const store = stores.get(name) ?? new Map<string, Response>();
      stores.set(name, store);
      return {
        addAll: async (requests: Request[]) => {
          for (const request of requests) {
            store.set(pathOf(request), new Response("guardado:" + pathOf(request)));
          }
        },
      };
    },
    match: async (target: string | FakeRequest, options: { cacheName: string }) =>
      stores.get(options.cacheName)?.get(pathOf(target))?.clone(),
    keys: async () => [...stores.keys()],
    delete: async (name: string) => stores.delete(name),
  };
  const self = {
    location: new URL(origin + "/"),
    addEventListener: (type: string, handler: (event: FakeEvent) => void) =>
      handlers.set(type, handler),
    skipWaiting: vi.fn(async () => undefined),
    clients: { claim: vi.fn(async () => undefined) },
  };
  const code = renderServiceWorker(template, files, "huella");
  runInNewContext(code, {
    self,
    caches,
    fetch: network,
    Request: ScopedRequest,
    Response,
    URL,
    Promise,
  });
  return { handlers, stores, network, self };
}

/** Dispara un evento de ciclo de vida y espera lo que el service worker pidió esperar. */
async function lifecycle(handlers: Map<string, (event: FakeEvent) => void>, type: string) {
  const pending: Promise<unknown>[] = [];
  handlers.get(type)?.({
    waitUntil: (promise) => pending.push(promise),
    respondWith: () => undefined,
  });
  await Promise.all(pending);
}

/** Dispara una petición. Devuelve la respuesta del service worker o null si no la atendió. */
async function request(
  handlers: Map<string, (event: FakeEvent) => void>,
  path: string,
  options: { method?: string; mode?: string } = {},
): Promise<Response | null> {
  let answer: Promise<Response> | null = null;
  handlers.get("fetch")?.({
    request: { url: origin + path, method: options.method ?? "GET", mode: options.mode ?? "cors" },
    waitUntil: () => undefined,
    respondWith: (response) => {
      answer = response;
    },
  });
  return answer;
}

const compiled = [
  "index.html",
  "assets/index-abc.js",
  "assets/index-abc.css",
  "assets/index-abc.js.map",
  "sw.js",
];

describe("lista de archivos de la estructura", () => {
  it("lleva index.html, lo compilado y public/, sin sw.js ni mapas", () => {
    const files = shellFiles(compiled);
    expect(files).toContain("/index.html");
    expect(files).toContain("/assets/index-abc.js");
    expect(files).toContain("/assets/index-abc.css");
    for (const file of PUBLIC_SHELL_FILES) {
      expect(files).toContain(file);
    }
    expect(files).not.toContain("/sw.js");
    expect(files).not.toContain("/assets/index-abc.js.map");
    expect(files.some((file) => file.startsWith("/api/"))).toBe(false);
    expect([...files].sort()).toEqual(files);
  });

  it("lleva los archivos de cada sección que se descarga aparte, para abrirlas sin conexión", () => {
    // D-075: el código se parte por secciones y los trozos compartidos van en archivos propios.
    const files = shellFiles([
      ...compiled,
      "assets/movements-d4e5.js",
      "assets/admin-f6a7.js",
      "assets/Dialog-b8c9.js",
    ]);
    expect(files).toContain("/assets/movements-d4e5.js");
    expect(files).toContain("/assets/admin-f6a7.js");
    expect(files).toContain("/assets/Dialog-b8c9.js");
  });

  it("cambia de versión cuando cambia un archivo sin huella en el nombre", () => {
    const files = shellFiles(compiled);
    const first = renderServiceWorker(template, files, "a");
    const second = renderServiceWorker(template, files, "b");
    expect(first).not.toContain("__KONTO_");
    expect(first).not.toEqual(second);
    expect(renderServiceWorker(template, files, "a")).toEqual(first);
  });
});

describe("service worker", () => {
  const files = shellFiles(compiled);

  it("al instalarse guarda solo la estructura de su versión", async () => {
    const worker = loadServiceWorker(files);
    await lifecycle(worker.handlers, "install");
    expect(worker.stores.size).toBe(1);
    const [name, store] = [...worker.stores.entries()][0]!;
    expect(name.startsWith("konto-shell-")).toBe(true);
    expect([...store.keys()].sort()).toEqual(files);
    expect(worker.self.skipWaiting).toHaveBeenCalled();
  });

  it("al activarse borra los cachés de versiones anteriores y ninguno más", async () => {
    const worker = loadServiceWorker(files);
    worker.stores.set("konto-shell-vieja", new Map());
    worker.stores.set("otro-cache", new Map());
    await lifecycle(worker.handlers, "install");
    await lifecycle(worker.handlers, "activate");
    const names = [...worker.stores.keys()];
    expect(names).not.toContain("konto-shell-vieja");
    expect(names).toContain("otro-cache");
    expect(names.filter((name) => name.startsWith("konto-shell-"))).toHaveLength(1);
    expect(worker.self.clients.claim).toHaveBeenCalled();
  });

  it("nunca atiende la API, otros métodos ni otros dominios", async () => {
    const worker = loadServiceWorker(files);
    await lifecycle(worker.handlers, "install");
    expect(await request(worker.handlers, "/api/v1/auth/session")).toBeNull();
    expect(await request(worker.handlers, "/api/v1/spaces", { mode: "navigate" })).toBeNull();
    expect(await request(worker.handlers, "/assets/index-abc.js", { method: "POST" })).toBeNull();
    let foreign: Promise<Response> | null = null;
    worker.handlers.get("fetch")?.({
      request: { url: "https://otro.test/assets/index-abc.js", method: "GET", mode: "cors" },
      waitUntil: () => undefined,
      respondWith: (response) => {
        foreign = response;
      },
    });
    expect(foreign).toBeNull();
  });

  it("abre las páginas desde la red sin guardarlas y, sin conexión, con la estructura", async () => {
    const worker = loadServiceWorker(files);
    await lifecycle(worker.handlers, "install");
    const sizes = () => [...worker.stores.values()].map((store) => store.size);
    const before = sizes();

    worker.network.mockResolvedValueOnce(new Response("página de la red"));
    const online = await request(worker.handlers, "/movimientos", { mode: "navigate" });
    expect(await online?.text()).toBe("página de la red");
    expect(sizes()).toEqual(before);

    worker.network.mockRejectedValueOnce(new TypeError("sin conexión"));
    const offline = await request(worker.handlers, "/movimientos", { mode: "navigate" });
    expect(await offline?.text()).toBe("guardado:/index.html");
  });

  it("sirve los archivos de la estructura desde el caché y deja pasar los demás", async () => {
    const worker = loadServiceWorker(files);
    await lifecycle(worker.handlers, "install");
    const asset = await request(worker.handlers, "/assets/index-abc.js");
    expect(await asset?.text()).toBe("guardado:/assets/index-abc.js");
    expect(worker.network).not.toHaveBeenCalled();
    expect(await request(worker.handlers, "/robots.txt")).toBeNull();
  });
});

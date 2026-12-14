// Cliente HTTP de la API de Konto. Todas las llamadas del frontend pasan por request():
// agrega el prefijo /api/v1, manda el token CSRF al modificar datos y convierte los errores
// del servidor en ApiError.

/** Prefijo de todas las rutas de la API. */
const API_PREFIX = "/api/v1";

/** Código de ApiError cuando no se pudo hablar con el servidor. No viene de la API. */
export const NETWORK_ERROR = "network";

/** Código de ApiError cuando la respuesta no tiene el formato de la API. No viene de la API. */
export const UNEXPECTED_RESPONSE = "unexpected_response";

/** Datos de un error de la API. */
interface ApiErrorDetail {
  /** Estado HTTP. Cero si no hubo respuesta. */
  status: number;
  /** Código del error (campo "code"). */
  code: string;
  /** Mensaje en español, listo para mostrarse. */
  message: string;
  /** Mensaje de cada campo con problema. */
  fields?: Record<string, string>;
  /** En los bloqueos, segundos que faltan para poder reintentar. */
  retryAfter?: number | null;
  /** En los bloqueos, si el servidor cerró además la sesión del navegador. */
  sessionClosed?: boolean;
  /** Identificador de la petición en los registros del servidor. */
  requestId?: string | null;
}

/**
 * Error de una llamada a la API. Su mensaje ya viene en español desde el servidor; el código
 * sirve para decidir qué hacer (por ejemplo, volver al inicio de sesión).
 */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly fields: Record<string, string>;
  readonly retryAfter: number | null;
  readonly sessionClosed: boolean;
  readonly requestId: string | null;

  constructor(detail: ApiErrorDetail) {
    super(detail.message);
    this.name = "ApiError";
    this.status = detail.status;
    this.code = detail.code;
    this.fields = detail.fields ?? {};
    this.retryAfter = detail.retryAfter ?? null;
    this.sessionClosed = detail.sessionClosed ?? false;
    this.requestId = detail.requestId ?? null;
  }
}

/**
 * Convierte cualquier valor atrapado en un catch en ApiError, para que las pantallas siempre
 * tengan un mensaje en español que mostrar.
 */
export function toApiError(error: unknown): ApiError {
  if (error instanceof ApiError) {
    return error;
  }
  return new ApiError({
    status: 0,
    code: UNEXPECTED_RESPONSE,
    message: "Ocurrió un error inesperado. Inténtalo de nuevo.",
  });
}

// Token CSRF de la sesión actual. Lo entrega el servidor con el estado de la sesión y vive
// solo en memoria: se pierde al recargar y se vuelve a pedir.
let csrfToken = "";

/** Guarda el token CSRF que se mandará en las peticiones que modifican datos. */
export function setCsrfToken(token: string): void {
  csrfToken = token;
}

/** Función que se llama cuando el servidor avisa que la sesión ya no es válida. */
type UnauthorizedListener = () => void;

const unauthorizedListeners = new Set<UnauthorizedListener>();

/**
 * Registra una función que se llama cuando una petición responde que la sesión terminó
 * (401 con código not_authenticated). Devuelve la función para quitar el registro.
 */
export function onUnauthorized(listener: UnauthorizedListener): () => void {
  unauthorizedListeners.add(listener);
  return () => {
    unauthorizedListeners.delete(listener);
  };
}

/** Dice si un valor es un objeto con propiedades (no nulo ni arreglo). */
function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Lee el cuerpo de una respuesta como JSON. Devuelve undefined si no lo es. */
async function readJson(response: Response): Promise<unknown> {
  const contentType = response.headers.get("Content-Type") ?? "";
  if (!contentType.includes("application/json")) {
    return undefined;
  }
  try {
    return await response.json();
  } catch {
    return undefined;
  }
}

/** Deja solo los mensajes de campo que son texto. */
function readFields(value: unknown): Record<string, string> {
  const fields: Record<string, string> = {};
  if (isRecord(value)) {
    for (const [name, message] of Object.entries(value)) {
      if (typeof message === "string") {
        fields[name] = message;
      }
    }
  }
  return fields;
}

/**
 * Arma el ApiError de una respuesta con estado de error. Si el cuerpo no trae el formato de
 * la API (por ejemplo, una página de error de un proxy), se usa un mensaje genérico.
 */
function errorFromResponse(status: number, body: unknown): ApiError {
  const detail = isRecord(body) && isRecord(body.error) ? body.error : null;
  if (detail === null || typeof detail.code !== "string" || typeof detail.message !== "string") {
    return new ApiError({
      status,
      code: UNEXPECTED_RESPONSE,
      message: `El servidor no respondió como se esperaba (estado ${status}). Inténtalo de nuevo.`,
    });
  }
  return new ApiError({
    status,
    code: detail.code,
    message: detail.message,
    fields: readFields(detail.fields),
    retryAfter: typeof detail.retry_after === "number" ? detail.retry_after : null,
    sessionClosed: detail.session_closed === true,
    requestId: typeof detail.request_id === "string" ? detail.request_id : null,
  });
}

/** Métodos HTTP que usa la API. */
export type Method = "GET" | "POST" | "PATCH" | "DELETE";

/**
 * Hace una petición a la API y devuelve el cuerpo de la respuesta ya interpretado. Las
 * respuestas 204 devuelven undefined. Cualquier falla se lanza como ApiError.
 */
export async function request<T>(method: Method, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
  }
  if (method !== "GET" && csrfToken !== "") {
    headers["X-CSRF-Token"] = csrfToken;
  }

  let response: Response;
  try {
    response = await fetch(API_PREFIX + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      // Las cookies de sesión solo viajan al mismo origen.
      credentials: "same-origin",
      cache: "no-store",
    });
  } catch {
    throw new ApiError({
      status: 0,
      code: NETWORK_ERROR,
      message: "No se pudo conectar con el servidor. Revisa tu conexión e inténtalo de nuevo.",
    });
  }

  if (response.status === 204) {
    return undefined as T;
  }
  const payload = await readJson(response);
  if (!response.ok) {
    const error = errorFromResponse(response.status, payload);
    if (error.status === 401 && error.code === "not_authenticated") {
      for (const listener of unauthorizedListeners) {
        listener();
      }
    }
    throw error;
  }
  if (payload === undefined) {
    throw new ApiError({
      status: response.status,
      code: UNEXPECTED_RESPONSE,
      message: "El servidor no respondió como se esperaba. Inténtalo de nuevo.",
    });
  }
  return payload as T;
}

/**
 * Arma la parte de consulta de una dirección (?a=1&b=2) con los parámetros que traen valor.
 * Los vacíos se omiten.
 */
export function queryString(parameters: Record<string, string | number | undefined>): string {
  const search = new URLSearchParams();
  for (const [name, value] of Object.entries(parameters)) {
    if (value !== undefined && value !== "") {
      search.set(name, String(value));
    }
  }
  const text = search.toString();
  return text === "" ? "" : `?${text}`;
}

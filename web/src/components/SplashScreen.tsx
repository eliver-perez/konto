import { Button } from "./Button";
import { Logo } from "./Logo";
import { Notice } from "./Notice";
import { Spinner } from "./Spinner";

/** Propiedades de SplashScreen. */
interface SplashScreenProps {
  /** Mensaje de error. Si viene, se muestra en lugar del indicador de carga. */
  error?: string;
  /** Acción del botón «Reintentar», cuando hubo un error. */
  onRetry?: () => void;
}

/**
 * Pantalla de espera que se ve al abrir la aplicación, mientras se averigua si hay sesión.
 * Si no se pudo hablar con el servidor, muestra el error y un botón para reintentar.
 */
export function SplashScreen({ error, onRetry }: SplashScreenProps) {
  return (
    <main className="splash">
      <Logo size="large" />
      {error === undefined ? (
        <div
          className="loading"
          role="status"
        >
          <Spinner large />
          <span className="visually-hidden">Cargando…</span>
        </div>
      ) : (
        <>
          <Notice tone="error">{error}</Notice>
          {onRetry !== undefined && <Button onClick={onRetry}>Reintentar</Button>}
        </>
      )}
    </main>
  );
}

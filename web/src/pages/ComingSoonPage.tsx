import { ComingSoon } from "../components/ComingSoon";
import { PageHeader } from "../components/PageHeader";

/** Propiedades de ComingSoonPage. */
interface ComingSoonPageProps {
  /** Nombre de la sección. */
  title: string;
  /** Qué habrá en la sección cuando exista. */
  description: string;
}

/**
 * Pantalla de una sección financiera que todavía no existe (Movimientos, Capturar,
 * Tarjetas). La navegación ya las muestra para que la estructura quede completa.
 */
export function ComingSoonPage({ title, description }: ComingSoonPageProps) {
  return (
    <div className="page">
      <PageHeader title={title} />
      <ComingSoon description={description} />
    </div>
  );
}

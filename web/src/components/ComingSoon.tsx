import { ClockIcon } from "./icons";

/** Propiedades de ComingSoon. */
interface ComingSoonProps {
  /** Qué habrá en la sección cuando exista. */
  description: string;
}

/** Aviso de «Próximamente» para las secciones que se construyen en las siguientes etapas. */
export function ComingSoon({ description }: ComingSoonProps) {
  return (
    <div className="card coming-soon">
      <span className="coming-soon__icon">
        <ClockIcon size={32} />
      </span>
      <h2>Próximamente</h2>
      <p className="muted">{description}</p>
    </div>
  );
}

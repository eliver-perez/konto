import type { ReactNode } from "react";

/** Propiedades de Card. */
interface CardProps {
  /** Título de la sección. */
  title?: string;
  /** Botones o enlaces que van a la derecha del título. */
  actions?: ReactNode;
  children: ReactNode;
}

/** Tarjeta: una sección de la página con su título y su contenido. */
export function Card({ title, actions, children }: CardProps) {
  return (
    <section className="card">
      {(title !== undefined || actions !== undefined) && (
        <div className="card__header">
          {title !== undefined && <h2>{title}</h2>}
          {actions}
        </div>
      )}
      {children}
    </section>
  );
}

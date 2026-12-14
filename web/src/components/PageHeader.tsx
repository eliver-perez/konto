import type { ReactNode } from "react";

import { useDocumentTitle } from "../hooks/useDocumentTitle";

/** Propiedades de PageHeader. */
interface PageHeaderProps {
  /** Título de la pantalla. También se pone en la pestaña del navegador. */
  title: string;
  /** Explicación breve debajo del título. */
  lead?: ReactNode;
  /** Botones de la pantalla, a la derecha del título. */
  actions?: ReactNode;
}

/** Encabezado de una pantalla: su título, una explicación breve y sus acciones. */
export function PageHeader({ title, lead, actions }: PageHeaderProps) {
  useDocumentTitle(title);
  return (
    <header className="page__header">
      <div className="page__heading">
        <h1>{title}</h1>
        {lead !== undefined && <p className="page__lead">{lead}</p>}
      </div>
      {actions !== undefined && <div className="cluster">{actions}</div>}
    </header>
  );
}

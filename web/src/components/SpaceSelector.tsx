import { useId } from "react";
import { useLocation, useNavigate } from "react-router";

import { classNames } from "../lib/classNames";
import { useSpaces } from "../spaces/SpaceContext";

/** Propiedades de SpaceSelector. */
interface SpaceSelectorProps {
  /**
   * Versión para la barra superior del celular: sin la palabra «Espacio» a la vista (sigue
   * ahí para los lectores de pantalla).
   */
  compact?: boolean;
}

/** Detalle de algo de un espacio (un movimiento, una cuenta): su identificador no existe en otro. */
const SPACE_DETAIL_PATTERN = /^\/(movimientos|cuentas)\/[^/]+$/;

/**
 * Dirección a la que se va al cambiar de espacio: la misma pantalla sin filtros, porque los de
 * la dirección (cuenta, categoría, persona) son del espacio anterior; y desde un detalle, su
 * lista.
 */
function pathForNewSpace(pathname: string): string {
  const detail = SPACE_DETAIL_PATTERN.exec(pathname);
  return detail === null ? pathname : `/${detail[1]}`;
}

/**
 * Selector de espacio (sección 15.3). Con varios espacios muestra una lista para cambiar de
 * uno a otro; con uno solo, su nombre, para que siempre se vea en cuál se está. Sin espacios
 * no muestra nada.
 *
 * Va en la barra superior del celular y en la barra lateral del escritorio.
 */
export function SpaceSelector({ compact = false }: SpaceSelectorProps) {
  const { spaces, current, select } = useSpaces();
  const id = useId();
  const navigate = useNavigate();
  const { pathname, search } = useLocation();
  if (current === null) {
    return null;
  }
  const labelClass = compact ? "visually-hidden" : "space-selector__label";
  if (spaces.length === 1) {
    return (
      <p className={classNames("space-selector", compact && "space-selector--compact")}>
        <span className={labelClass}>Espacio: </span>
        <span className="space-selector__name">{current.name}</span>
      </p>
    );
  }
  return (
    <div className={classNames("space-selector", compact && "space-selector--compact")}>
      <label
        className={labelClass}
        htmlFor={id}
      >
        Espacio
      </label>
      <select
        id={id}
        className="field__input space-selector__input"
        value={current.id}
        onChange={(event) => {
          select(event.target.value);
          const target = pathForNewSpace(pathname);
          if (target !== pathname || search !== "") {
            navigate(target, { replace: true });
          }
        }}
      >
        {spaces.map((space) => (
          <option
            key={space.id}
            value={space.id}
          >
            {space.name}
          </option>
        ))}
      </select>
    </div>
  );
}

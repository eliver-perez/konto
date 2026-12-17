import { SPACE_ROLE_LABELS } from "../../lib/labels";
import type { NoticeKind, NotificationPref } from "../../lib/types";
import { NoticeToggle } from "./NoticeToggle";
import { NotificationPrefRow } from "./NotificationPrefRow";

/** Texto de la casilla de cada aviso que no lleva días de anticipación. */
const TOGGLE_LABELS: Record<Exclude<NoticeKind, "payment_due">, string> = {
  budget: "Avisarme cuando un tope llegue a su primer aviso y al 100 %",
  recurring: "Avisarme de cargos recurrentes nuevos, que suben de precio o que no llegan",
  weekly_summary: "Mandarme el resumen semanal los lunes por la mañana",
};

/** Nombre corto de cada aviso, para el mensaje de guardado. */
const NOTICE_NAMES: Record<NoticeKind, string> = {
  payment_due: "Avisos de pago",
  budget: "Avisos de topes",
  recurring: "Avisos de recurrentes",
  weekly_summary: "Resumen semanal",
};

/** Propiedades de SpaceNotices. */
interface SpaceNoticesProps {
  /** Los avisos de un espacio, en el orden en que los manda el servidor. */
  prefs: ReadonlyArray<NotificationPref>;
  /** Se llama con el aviso guardado y su descripción. */
  onSaved: (pref: NotificationPref, label: string) => void;
}

/**
 * Avisos de un espacio en «Mis avisos»: el de pago de tarjeta con sus días de anticipación y las
 * casillas de los demás. Solo se muestran los que aplican al rol del usuario (el de pago y el
 * resumen, a Titulares y Editores; topes y recurrentes, a Titulares); al Lector se le explica
 * que no recibe avisos del espacio.
 */
export function SpaceNotices({ prefs, onSaved }: SpaceNoticesProps) {
  const first = prefs[0];
  if (first === undefined) {
    return null;
  }
  const role = SPACE_ROLE_LABELS[first.role];
  const available = prefs.filter((pref) => pref.available);
  return (
    <section className="stack stack--tight">
      <h3>
        {first.space_name} <span className="muted">· {role}</span>
      </h3>
      {available.length === 0 && (
        <p className="muted">
          Como {role.toLowerCase()} no recibes avisos de este espacio: solo los recibe quien
          captura.
        </p>
      )}
      {available.map((pref) =>
        pref.kind === "payment_due" ? (
          <NotificationPrefRow
            key={pref.kind}
            pref={pref}
            onSaved={(saved) => onSaved(saved, NOTICE_NAMES.payment_due)}
          />
        ) : (
          <NoticeToggle
            key={pref.kind}
            pref={pref}
            label={TOGGLE_LABELS[pref.kind]}
            onSaved={(saved) => onSaved(saved, NOTICE_NAMES[pref.kind])}
          />
        ),
      )}
    </section>
  );
}

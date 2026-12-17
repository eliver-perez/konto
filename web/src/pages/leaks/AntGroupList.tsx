import { PersonColor } from "../../components/PersonColor";
import type { AntGroup } from "../../lib/analysisTypes";
import { formatCount, formatMoney } from "../../lib/format";

/** Propiedades de AntGroupList. */
interface AntGroupListProps {
  title: string;
  groups: ReadonlyArray<AntGroup>;
  currency: string;
  /** Nombre que se muestra de cada grupo. */
  label: (group: AntGroup) => string;
}

/** Lista de los comercios o las categorías con más compras chicas, con su número y su total. */
export function AntGroupList({ title, groups, currency, label }: AntGroupListProps) {
  return (
    <div className="stack stack--tight">
      <h3>{title}</h3>
      <ul className="stack stack--tight">
        {groups.map((group) => (
          <li
            key={group.key}
            className="amount-row"
          >
            <span className="person-name">
              {group.color !== undefined && group.color !== "" && (
                <PersonColor color={group.color} />
              )}
              <span>{label(group)}</span>
            </span>
            <span className="amount">
              {formatMoney(group.total_cents, currency, currency)}
              <span className="muted">
                {" · "}
                {formatCount(group.count)} {group.count === 1 ? "compra" : "compras"}
              </span>
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

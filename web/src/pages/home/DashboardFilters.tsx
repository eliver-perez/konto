import { Button } from "../../components/Button";
import { Field } from "../../components/Field";
import { MonthNav } from "../../components/MonthNav";
import { SelectField } from "../../components/SelectField";
import { monthRange } from "../../lib/dates";
import { accountOptions, personOptions } from "../../lib/ledgerOptions";
import type { Account } from "../../lib/ledgerTypes";
import type { Person } from "../../lib/types";
import { type BoardFilter, SCOPE_OPTIONS } from "./boardFilter";

/** Propiedades de DashboardFilters. */
interface DashboardFiltersProps {
  filter: BoardFilter;
  /** Mes en curso «AAAA-MM»: el selector de mes no avanza más allá. */
  latest: string;
  people: ReadonlyArray<Person>;
  accounts: ReadonlyArray<Account>;
  /** Problema del rango de fechas, si lo hay; mientras tanto el tablero muestra lo anterior. */
  problem: string | null;
  onChange: (filter: BoardFilter) => void;
}

/**
 * Filtros globales del tablero (sección 12.5), en una sola franja encima de todo lo que filtran:
 * primero el periodo (mes por mes, o entre dos fechas) y después la persona, la cuenta y negocio
 * o personal. El espacio se elige en la barra superior, como en el resto de la aplicación.
 */
export function DashboardFilters({
  filter,
  latest,
  people,
  accounts,
  problem,
  onChange,
}: DashboardFiltersProps) {
  const set = (changes: Partial<BoardFilter>) => onChange({ ...filter, ...changes });

  /** Cambia entre mes y fechas; las fechas empiezan con las del mes que se veía. */
  function switchMode() {
    if (filter.mode === "month") {
      set({ mode: "range", ...monthRange(filter.month) });
    } else {
      set({ mode: "month" });
    }
  }

  return (
    <section
      className="dashboard-filters"
      aria-label="Filtros del tablero"
    >
      <div className="cluster cluster--between">
        {filter.mode === "month" ? (
          <MonthNav
            month={filter.month}
            latest={latest}
            onChange={(month) => set({ month })}
          />
        ) : (
          <p className="dashboard-filters__period">Periodo entre dos fechas</p>
        )}
        <Button
          variant="secondary"
          small
          onClick={switchMode}
        >
          {filter.mode === "month" ? "Elegir fechas" : "Ver por mes"}
        </Button>
      </div>
      <div className="filters">
        {filter.mode === "range" && (
          <>
            <Field
              label="Desde"
              type="date"
              value={filter.from}
              onValueChange={(from) => set({ from })}
            />
            <Field
              label="Hasta"
              type="date"
              value={filter.to}
              onValueChange={(to) => set({ to })}
              error={problem ?? undefined}
            />
          </>
        )}
        <SelectField
          label="Persona"
          value={filter.personId}
          options={[{ value: "", label: "Todas" }, ...personOptions(people, filter.personId)]}
          onValueChange={(personId) => set({ personId })}
        />
        <SelectField
          label="Cuenta"
          value={filter.accountId}
          options={[{ value: "", label: "Todas" }, ...accountOptions(accounts, filter.accountId)]}
          onValueChange={(accountId) => set({ accountId })}
        />
        <SelectField
          label="Negocio o personal"
          value={filter.scope}
          options={SCOPE_OPTIONS}
          onValueChange={(scope) => set({ scope })}
        />
      </div>
    </section>
  );
}

import { PersonColor } from "../../components/PersonColor";
import type { Category } from "../../lib/ledgerTypes";

/** Propiedades de QuickCategoryGrid. */
interface QuickCategoryGridProps {
  categories: ReadonlyArray<Category>;
  /** Categoría elegida; vacío si ninguna. */
  value: string;
  onChange: (categoryId: string) => void;
  error?: string;
}

/**
 * Las 8 categorías que más usa quien captura, como botones grandes en dos columnas (cuatro en
 * pantallas anchas), para elegir con el pulgar (sección 8.2). Tocar la elegida la quita: sin
 * categoría, la proponen las reglas o queda «Sin categoría».
 */
export function QuickCategoryGrid({ categories, value, onChange, error }: QuickCategoryGridProps) {
  return (
    <fieldset className="field quick-categories">
      <legend className="field__label">Categoría</legend>
      <div className="quick-categories__grid">
        {categories.map((category) => (
          <button
            key={category.id}
            type="button"
            className="quick-categories__button"
            aria-pressed={value === category.id}
            onClick={() => onChange(value === category.id ? "" : category.id)}
          >
            <PersonColor color={category.color} />
            <span>{category.name}</span>
          </button>
        ))}
      </div>
      {error !== undefined && <p className="field__error">{error}</p>}
    </fieldset>
  );
}

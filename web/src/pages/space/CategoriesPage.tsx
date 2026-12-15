import { useCallback, useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { PersonColor } from "../../components/PersonColor";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { listCategories, setCategoryArchived } from "../../lib/ledgerEndpoints";
import { categoryTree } from "../../lib/ledgerOptions";
import type { Category, CategoryKind } from "../../lib/ledgerTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { CategoryDialog } from "./CategoryDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog =
  | { kind: "create"; categoryKind: CategoryKind; parentId?: string }
  | { kind: "edit"; category: Category }
  | null;

/**
 * Categorías del espacio (sección 7.10), para su Titular: las de gasto y las de ingreso, cada
 * principal seguida de sus subcategorías. Archivar una categoría la deja de ofrecer sin tocar
 * los movimientos que la tienen. Las de sistema («Sin categoría», «Sin registrar», «Intereses
 * y comisiones») se pueden renombrar y colorear, pero no archivar.
 */
export function CategoriesPage() {
  const space = useCurrentSpace();
  const load = useCallback(() => listCategories(space.id), [space.id]);
  const categories = useLoad(load);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();

  /** Cierra el diálogo, avisa del resultado y vuelve a leer las categorías. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    categories.reload();
  };

  /** Archiva o restaura una categoría. */
  const toggle = (category: Category) => {
    const archive = category.archived_at === null;
    setMessage(null);
    void submit.run(async () => {
      await setCategoryArchived(space.id, category.id, archive);
      handleDone(
        archive ? `${category.name} quedó archivada.` : `${category.name} quedó restaurada.`,
      );
    });
  };

  if (categories.data === null) {
    return categories.error !== null ? (
      <ErrorState
        message={categories.error.message}
        onRetry={categories.reload}
      />
    ) : (
      <Loading />
    );
  }
  const all = categories.data.items;

  const columns: ReadonlyArray<Column<Category>> = [
    {
      key: "name",
      header: "Categoría",
      render: (category) => (
        <span
          className={
            category.parent_id === null
              ? "cluster cluster--tight"
              : "cluster cluster--tight category-child"
          }
        >
          <span className="person-name">
            <PersonColor color={category.color} />
            <span className={category.parent_id === null ? "table__primary" : undefined}>
              {category.name}
            </span>
          </span>
          {category.is_system && <Badge>Sistema</Badge>}
          {category.archived_at !== null && <Badge tone="warning">Archivada</Badge>}
        </span>
      ),
    },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (category) => (
        <span className="cluster cluster--tight cluster--end">
          {category.parent_id === null && !category.is_system && category.archived_at === null && (
            <Button
              variant="secondary"
              small
              onClick={() =>
                setDialog({ kind: "create", categoryKind: category.kind, parentId: category.id })
              }
            >
              Subcategoría
            </Button>
          )}
          {category.archived_at === null && (
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "edit", category })}
            >
              Editar
            </Button>
          )}
          {!category.is_system && (
            <Button
              variant="secondary"
              small
              onClick={() => toggle(category)}
            >
              {category.archived_at === null ? "Archivar" : "Restaurar"}
            </Button>
          )}
        </span>
      ),
    },
  ];

  /** Una tarjeta con las categorías de un tipo. */
  const section = (kind: CategoryKind, title: string) => (
    <Card
      title={title}
      actions={
        <Button
          small
          onClick={() => setDialog({ kind: "create", categoryKind: kind })}
        >
          Agregar
        </Button>
      }
    >
      <DataList
        caption={title}
        columns={columns}
        rows={categoryTree(all, kind)}
        rowKey={(category) => category.id}
        empty="No hay categorías de este tipo."
      />
    </Card>
  );

  return (
    <div className="stack">
      <h2>Categorías</h2>
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      {section("expense", "Gastos")}
      {section("income", "Ingresos")}
      {dialog?.kind === "create" && (
        <CategoryDialog
          spaceId={space.id}
          kind={dialog.categoryKind}
          parentId={dialog.parentId}
          categories={all}
          onClose={() => setDialog(null)}
          onSaved={(category) => handleDone(`${category.name} quedó guardada.`)}
        />
      )}
      {dialog?.kind === "edit" && (
        <CategoryDialog
          spaceId={space.id}
          kind={dialog.category.kind}
          category={dialog.category}
          categories={all}
          onClose={() => setDialog(null)}
          onSaved={(category) => handleDone(`${category.name} quedó guardada.`)}
        />
      )}
    </div>
  );
}

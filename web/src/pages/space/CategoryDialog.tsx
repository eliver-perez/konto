import { useState } from "react";

import { Button } from "../../components/Button";
import { ColorField } from "../../components/ColorField";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import { createCategory, updateCategory } from "../../lib/ledgerEndpoints";
import { LEDGER_COLORS } from "../../lib/ledgerLabels";
import type { Category, CategoryFields, CategoryKind } from "../../lib/ledgerTypes";

/** Propiedades de CategoryDialog. */
interface CategoryDialogProps {
  spaceId: string;
  /** Tipo de la categoría nueva; al editar, el de la categoría. */
  kind: CategoryKind;
  /** Categoría a editar. Sin ella, el diálogo da de alta una. */
  category?: Category;
  /** Madre con la que arranca una subcategoría nueva. */
  parentId?: string;
  /** Todas las categorías del espacio, para ofrecer la madre. */
  categories: ReadonlyArray<Category>;
  onClose: () => void;
  onSaved: (category: Category) => void;
}

/**
 * Diálogo para dar de alta o editar una categoría o subcategoría del espacio: nombre, madre
 * (solo hay dos niveles), color y orden. El ícono que ya tenga se conserva: la edición manda
 * todos los datos (D-038) y un ícono vacío lo quitaría.
 */
export function CategoryDialog({
  spaceId,
  kind,
  category,
  parentId,
  categories,
  onClose,
  onSaved,
}: CategoryDialogProps) {
  const [name, setName] = useState(category?.name ?? "");
  const [parent, setParent] = useState(category?.parent_id ?? parentId ?? "");
  const [color, setColor] = useState(category?.color ?? "");
  const [order, setOrder] = useState(category === undefined ? "" : String(category.sort_order));
  const submit = useSubmit();
  const hasChildren =
    category !== undefined && categories.some((item) => item.parent_id === category.id);

  // Solo hay dos niveles: la madre es una categoría principal del mismo tipo, en uso y que no
  // es de sistema. Una categoría con subcategorías no puede volverse subcategoría.
  const parents = categories.filter(
    (item) =>
      item.kind === kind &&
      item.parent_id === null &&
      !item.is_system &&
      item.id !== category?.id &&
      (item.archived_at === null || item.id === category?.parent_id),
  );

  /** Manda el alta o la edición completa. */
  const handleSubmit = () => {
    const sortOrder = order.trim() === "" ? undefined : Number(order);
    if (sortOrder !== undefined && !Number.isInteger(sortOrder)) {
      submit.fail({ sort_order: "Escribe un número entero." });
      return;
    }
    const fields: CategoryFields = {
      name: name.trim(),
      parent_id: parent,
      color,
      icon: category?.icon ?? "",
      sort_order: sortOrder,
    };
    void submit.run(async () => {
      onSaved(
        category === undefined
          ? await createCategory(spaceId, kind, fields)
          : await updateCategory(spaceId, category.id, fields),
      );
    });
  };

  return (
    <Dialog
      title={category === undefined ? "Agregar categoría" : `Editar ${category.name}`}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <Field
            label="Nombre"
            value={name}
            onValueChange={setName}
            maxLength={100}
            autoComplete="off"
            error={submit.fields.name}
          />
          {!category?.is_system && !hasChildren && (
            <SelectField
              label="Dentro de"
              value={parent}
              options={[
                { value: "", label: "Ninguna (categoría principal)" },
                ...parents.map((item) => ({ value: item.id, label: item.name })),
              ]}
              onValueChange={setParent}
              error={submit.fields.parent_id}
            />
          )}
          <ColorField
            label="Color"
            value={color}
            colors={LEDGER_COLORS}
            onValueChange={setColor}
            allowAutomatic={category === undefined}
            error={submit.fields.color}
          />
          <Field
            label="Orden"
            value={order}
            onValueChange={setOrder}
            inputMode="numeric"
            hint={
              category === undefined
                ? "Vacío la pone al final de su grupo."
                : "Las de número menor van primero."
            }
            error={submit.fields.sort_order}
          />
        </DialogBody>
        <DialogFooter>
          <Button
            variant="secondary"
            disabled={submit.busy}
            onClick={onClose}
          >
            Cancelar
          </Button>
          <Button
            type="submit"
            busy={submit.busy}
          >
            {category === undefined ? "Agregar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

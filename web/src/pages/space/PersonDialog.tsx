import { useState } from "react";

import { Button } from "../../components/Button";
import { ColorField } from "../../components/ColorField";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField, type SelectOption } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { Person, PersonInput, PersonUpdate } from "../../lib/types";

/** Propiedades de PersonDialog. */
interface PersonDialogProps {
  /** Espacio de la persona. */
  spaceId: string;
  /** Persona a editar. Sin ella, el diálogo crea una nueva. */
  person?: Person;
  /** Claves de los colores que se pueden elegir. */
  colors: ReadonlyArray<string>;
  /**
   * Usuarios que se le pueden ligar: los miembros del espacio que todavía no tienen
   * persona y, al editar, el que ya tiene ligado.
   */
  users: ReadonlyArray<SelectOption<string>>;
  /** Se llama al cancelar, o al guardar sin haber cambiado nada. */
  onClose: () => void;
  /** Se llama con la persona como quedó. */
  onSaved: (person: Person) => void;
}

/**
 * Diálogo para crear o editar una persona del espacio: su nombre, su color y, si entra a
 * Konto, su usuario. Una persona sin usuario sirve para atribuirle movimientos a alguien
 * que no usa la aplicación.
 */
export function PersonDialog({
  spaceId,
  person,
  colors,
  users,
  onClose,
  onSaved,
}: PersonDialogProps) {
  const [name, setName] = useState(person?.name ?? "");
  // Al crear, sin color elegido el servidor pone el menos usado.
  const [color, setColor] = useState(person?.color ?? "");
  const [userId, setUserId] = useState(person?.user_id ?? "");
  const submit = useSubmit();

  /** Manda al servidor la persona nueva. */
  const create = (cleanName: string) => {
    const input: PersonInput = { name: cleanName };
    if (color !== "") {
      input.color = color;
    }
    if (userId !== "") {
      input.user_id = userId;
    }
    void submit.run(async () => {
      onSaved(await endpoints.createPerson(spaceId, input));
    });
  };

  /** Manda al servidor solo los campos que cambiaron. Sin cambios, solo cierra. */
  const update = (current: Person, cleanName: string) => {
    const changes: PersonUpdate = {};
    if (cleanName !== current.name) {
      changes.name = cleanName;
    }
    if (color !== current.color) {
      changes.color = color;
    }
    if (userId !== current.user_id) {
      changes.user_id = userId;
    }
    if (Object.keys(changes).length === 0) {
      onClose();
      return;
    }
    void submit.run(async () => {
      onSaved(await endpoints.updatePerson(spaceId, current.id, changes));
    });
  };

  /** Revisa lo evidente y guarda. */
  const handleSubmit = () => {
    const cleanName = name.trim();
    if (cleanName === "") {
      submit.fail({ name: "Escribe el nombre de la persona." });
      return;
    }
    if (person === undefined) {
      create(cleanName);
    } else {
      update(person, cleanName);
    }
  };

  return (
    <Dialog
      title={person === undefined ? "Agregar persona" : "Editar persona"}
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
          <ColorField
            label="Color"
            value={color}
            colors={colors}
            onValueChange={setColor}
            allowAutomatic={person === undefined}
            error={submit.fields.color}
          />
          {users.length > 0 && (
            <SelectField
              label="Usuario ligado"
              value={userId}
              options={[{ value: "", label: "Sin usuario" }, ...users]}
              onValueChange={setUserId}
              hint="El usuario de Konto que es esta persona, si tiene uno."
              error={submit.fields.user_id}
            />
          )}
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
            {person === undefined ? "Agregar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}

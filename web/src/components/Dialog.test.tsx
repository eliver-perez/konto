import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ConfirmDialog } from "./ConfirmDialog";
import { Dialog, DialogBody } from "./Dialog";
import { Field } from "./Field";

describe("Dialog", () => {
  it("se abre como modal al montarse, con su título como nombre", () => {
    render(
      <Dialog
        title="Nuevo cliente"
        onClose={() => undefined}
      >
        <DialogBody>Contenido</DialogBody>
      </Dialog>,
    );
    const dialog = screen.getByRole("dialog", { name: "Nuevo cliente" });
    expect(dialog.hasAttribute("open")).toBe(true);
  });

  it("empieza con el foco en el primer campo del formulario", () => {
    render(
      <Dialog
        title="Nuevo cliente"
        onClose={() => undefined}
      >
        <DialogBody>
          <Field
            label="Nombre"
            value=""
            onValueChange={() => undefined}
          />
        </DialogBody>
      </Dialog>,
    );
    expect(document.activeElement).toBe(screen.getByLabelText("Nombre"));
  });

  it("se cierra con el botón de cerrar y con Escape", () => {
    const onClose = vi.fn();
    render(
      <Dialog
        title="Ejemplo"
        onClose={onClose}
      >
        <DialogBody>Contenido</DialogBody>
      </Dialog>,
    );
    fireEvent.click(screen.getByRole("button", { name: "Cerrar" }));
    expect(onClose).toHaveBeenCalledTimes(1);

    // El navegador manda el evento «cancel» al pulsar Escape en un diálogo modal.
    const cancel = new Event("cancel", { cancelable: true });
    screen.getByRole("dialog").dispatchEvent(cancel);
    expect(onClose).toHaveBeenCalledTimes(2);
    // El diálogo no se cierra por su cuenta: lo decide quien lo dibuja.
    expect(cancel.defaultPrevented).toBe(true);
  });

  it("mientras hay una operación en curso no se puede cerrar", () => {
    const onClose = vi.fn();
    render(
      <Dialog
        title="Ejemplo"
        onClose={onClose}
        busy
      >
        <DialogBody>Contenido</DialogBody>
      </Dialog>,
    );
    expect(screen.getByRole("button", { name: "Cerrar" }).hasAttribute("disabled")).toBe(true);
    screen.getByRole("dialog").dispatchEvent(new Event("cancel", { cancelable: true }));
    expect(onClose).not.toHaveBeenCalled();
  });

  it("se cierra al desmontarse", () => {
    const { rerender } = render(
      <Dialog
        title="Ejemplo"
        onClose={() => undefined}
      >
        <DialogBody>Contenido</DialogBody>
      </Dialog>,
    );
    const dialog = screen.getByRole("dialog");
    rerender(<p>Sin diálogo</p>);
    expect(dialog.hasAttribute("open")).toBe(false);
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

describe("ConfirmDialog", () => {
  it("explica la acción y avisa al confirmar o cancelar", () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();
    render(
      <ConfirmDialog
        title="Suspender a Familia Ejemplo"
        confirmLabel="Suspender"
        danger
        onConfirm={onConfirm}
        onCancel={onCancel}
      >
        Sus usuarios no podrán entrar.
      </ConfirmDialog>,
    );
    expect(screen.getByRole("dialog").textContent).toContain("Sus usuarios no podrán entrar.");

    const confirm = screen.getByRole("button", { name: "Suspender" });
    expect(confirm.className).toContain("button--danger");
    fireEvent.click(confirm);
    expect(onConfirm).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "Cancelar" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("muestra el error si la acción falló", () => {
    render(
      <ConfirmDialog
        title="Suspender"
        confirmLabel="Suspender"
        error="El cliente ya está suspendido."
        onConfirm={() => undefined}
        onCancel={() => undefined}
      >
        Texto
      </ConfirmDialog>,
    );
    expect(screen.getByRole("alert").textContent).toBe("El cliente ya está suspendido.");
  });
});

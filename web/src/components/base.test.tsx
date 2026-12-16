// Pruebas de los componentes base: botón, campos, aviso, tabla, lista de datos, importe y
// selector de tema.

import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "../lib/api";
import { formatDateTime } from "../lib/dates";
import { NO_VALUE } from "../lib/format";
import { THEME_STORAGE_KEY } from "../lib/theme";
import { Button } from "./Button";
import { simulateNarrowScreen } from "../test/narrowScreen";
import { Checkbox } from "./Checkbox";
import { DataList } from "./DataList";
import { DateTimeText } from "./DateTimeText";
import { Field } from "./Field";
import { Form } from "./Form";
import { FormError } from "./FormError";
import { LoadMore } from "./LoadMore";
import { Money } from "./Money";
import { Notice } from "./Notice";
import { PasswordField } from "./PasswordField";
import { SelectField } from "./SelectField";
import { type Column, Table } from "./Table";
import { ThemeSelect } from "./ThemeSelect";

describe("Button", () => {
  it("por omisión no envía formularios", () => {
    const onSubmit = vi.fn();
    render(
      <Form onSubmit={onSubmit}>
        <Button>Cancelar</Button>
      </Form>,
    );
    const button = screen.getByRole("button", { name: "Cancelar" });
    expect(button.getAttribute("type")).toBe("button");
    fireEvent.click(button);
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("mientras está ocupado no se puede pulsar y lo anuncia", () => {
    const onClick = vi.fn();
    render(
      <Button
        busy
        onClick={onClick}
      >
        Guardar
      </Button>,
    );
    const button = screen.getByRole("button", { name: "Guardar" });
    expect(button.hasAttribute("disabled")).toBe(true);
    expect(button.getAttribute("aria-busy")).toBe("true");
    fireEvent.click(button);
    expect(onClick).not.toHaveBeenCalled();
  });

  it("aplica la variante y el tamaño como clases", () => {
    render(
      <Button
        variant="danger"
        small
      >
        Desactivar
      </Button>,
    );
    const classes = screen.getByRole("button").className;
    expect(classes).toContain("button--danger");
    expect(classes).toContain("button--small");
  });
});

describe("Form", () => {
  it("avisa del envío sin recargar la página", () => {
    const onSubmit = vi.fn();
    const { container } = render(
      <Form onSubmit={onSubmit}>
        <Button type="submit">Enviar</Button>
      </Form>,
    );
    const form = container.querySelector("form");
    expect(form).not.toBeNull();
    // fireEvent devuelve false cuando el manejador canceló el comportamiento del navegador.
    expect(fireEvent.submit(form as HTMLFormElement)).toBe(false);
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });
});

describe("Field", () => {
  it("liga la etiqueta con el campo y entrega lo que se escribe", () => {
    const onValueChange = vi.fn();
    render(
      <Field
        label="Correo"
        value=""
        onValueChange={onValueChange}
      />,
    );
    fireEvent.change(screen.getByLabelText("Correo"), { target: { value: "ana@ejemplo.test" } });
    expect(onValueChange).toHaveBeenCalledWith("ana@ejemplo.test");
  });

  it("marca el campo como inválido y liga el mensaje de error y la ayuda", () => {
    render(
      <Field
        label="Correo"
        value="x"
        onValueChange={() => undefined}
        hint="El correo con el que entras."
        error="Escribe un correo válido."
      />,
    );
    const input = screen.getByLabelText("Correo");
    expect(input.getAttribute("aria-invalid")).toBe("true");
    const described = (input.getAttribute("aria-describedby") ?? "").split(" ");
    const texts = described.map((id) => document.getElementById(id)?.textContent);
    expect(texts).toEqual(["El correo con el que entras.", "Escribe un correo válido."]);
  });

  it("sin error no se marca como inválido", () => {
    render(
      <Field
        label="Nombre"
        value=""
        onValueChange={() => undefined}
      />,
    );
    const input = screen.getByLabelText("Nombre");
    expect(input.hasAttribute("aria-invalid")).toBe(false);
    expect(input.hasAttribute("aria-describedby")).toBe(false);
  });
});

describe("PasswordField", () => {
  it("oculta la contraseña y la muestra al pedirlo", () => {
    render(
      <PasswordField
        label="Contraseña"
        value="secreto"
        onValueChange={() => undefined}
        autoComplete="current-password"
      />,
    );
    const input = screen.getByLabelText("Contraseña");
    expect(input.getAttribute("type")).toBe("password");
    expect(input.getAttribute("autocomplete")).toBe("current-password");

    fireEvent.click(screen.getByRole("button", { name: "Mostrar la contraseña" }));
    expect(input.getAttribute("type")).toBe("text");

    fireEvent.click(screen.getByRole("button", { name: "Ocultar la contraseña" }));
    expect(input.getAttribute("type")).toBe("password");
  });

  it("entrega la contraseña tal cual, con sus espacios", () => {
    const onValueChange = vi.fn();
    render(
      <PasswordField
        label="Contraseña"
        value=""
        onValueChange={onValueChange}
        autoComplete="new-password"
      />,
    );
    fireEvent.change(screen.getByLabelText("Contraseña"), {
      target: { value: "  con espacios  " },
    });
    expect(onValueChange).toHaveBeenCalledWith("  con espacios  ");
  });
});

describe("SelectField y Checkbox", () => {
  it("la lista entrega el valor elegido", () => {
    const onValueChange = vi.fn();
    render(
      <SelectField
        label="Estado"
        value=""
        options={[
          { value: "", label: "Todos" },
          { value: "active", label: "Activos" },
        ]}
        onValueChange={onValueChange}
      />,
    );
    fireEvent.change(screen.getByLabelText("Estado"), { target: { value: "active" } });
    expect(onValueChange).toHaveBeenCalledWith("active");
  });

  it("la casilla entrega si quedó marcada", () => {
    const onCheckedChange = vi.fn();
    render(
      <Checkbox
        checked={false}
        onCheckedChange={onCheckedChange}
      >
        Recordar este dispositivo
      </Checkbox>,
    );
    fireEvent.click(screen.getByLabelText("Recordar este dispositivo"));
    expect(onCheckedChange).toHaveBeenCalledWith(true);
  });
});

describe("Notice y FormError", () => {
  it("los avisos de error se anuncian de inmediato y los demás no interrumpen", () => {
    render(
      <>
        <Notice tone="error">Algo falló.</Notice>
        <Notice tone="success">Listo.</Notice>
      </>,
    );
    expect(screen.getByRole("alert").textContent).toBe("Algo falló.");
    expect(screen.getByRole("status").textContent).toBe("Listo.");
  });

  it("FormError no dibuja nada sin error", () => {
    const { container } = render(<FormError error={null} />);
    expect(container.textContent).toBe("");
  });

  it("FormError muestra el mensaje y la referencia de las fallas internas", () => {
    const error = new ApiError({
      status: 500,
      code: "internal_error",
      message: "Ocurrió un error inesperado.",
      requestId: "abc123",
    });
    render(<FormError error={error} />);
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("Ocurrió un error inesperado.");
    expect(alert.textContent).toContain("Referencia: abc123");
  });
});

describe("Table", () => {
  interface Row {
    id: string;
    name: string;
    total: number;
  }
  const columns: Column<Row>[] = [
    { key: "name", header: "Nombre", render: (row) => row.name },
    { key: "total", header: "Total", align: "right", render: (row) => String(row.total) },
  ];

  it("dibuja los encabezados y una fila por elemento", () => {
    render(
      <Table
        caption="Ejemplo"
        columns={columns}
        rows={[
          { id: "1", name: "Uno", total: 10 },
          { id: "2", name: "Dos", total: 20 },
        ]}
        rowKey={(row) => row.id}
        empty="Sin filas."
      />,
    );
    expect(screen.getAllByRole("columnheader").map((cell) => cell.textContent)).toEqual([
      "Nombre",
      "Total",
    ]);
    expect(screen.getAllByRole("row")).toHaveLength(3);
    expect(screen.getByRole("cell", { name: "20" }).className).toContain("table__cell--right");
    expect(screen.queryByText("Sin filas.")).toBeNull();
  });

  it("sin filas solo muestra el texto que lo explica, dentro del marco con su nombre", () => {
    render(
      <Table
        caption="Ejemplo"
        columns={columns}
        rows={[]}
        rowKey={(row) => row.id}
        empty="Sin filas."
      />,
    );
    expect(screen.getByRole("region", { name: "Ejemplo" }).textContent).toBe("Sin filas.");
    // Sin encabezados: en un celular el mensaje se lee completo, sin desplazar de lado.
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("su marco tiene nombre y se puede enfocar para desplazarlo con el teclado", () => {
    render(
      <Table
        caption="Ejemplo"
        columns={columns}
        rows={[{ id: "1", name: "Uno", total: 10 }]}
        rowKey={(row) => row.id}
        empty="Sin filas."
      />,
    );
    expect(screen.getByRole("region", { name: "Ejemplo" }).getAttribute("tabindex")).toBe("0");
  });
});

describe("DataList", () => {
  interface Row {
    id: string;
    name: string;
    total: number;
  }
  const columns: Column<Row>[] = [
    { key: "when", header: "Fecha", card: "aside", render: () => "09 dic 2026" },
    { key: "name", header: "Nombre", render: (row) => row.name },
    { key: "total", header: "Total", align: "right", render: (row) => String(row.total) },
    { key: "secret", header: "Oculto", card: "hidden", render: () => "no se ve" },
    {
      key: "actions",
      header: "Acciones",
      card: "actions",
      render: (row) => <Button small>Editar {row.name}</Button>,
    },
  ];
  const rows = [
    { id: "1", name: "Uno", total: 10 },
    { id: "2", name: "Dos", total: 20 },
  ];

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("en escritorio es una tabla", () => {
    simulateNarrowScreen(false);
    render(
      <DataList
        caption="Ejemplo"
        columns={columns}
        rows={rows}
        rowKey={(row) => row.id}
        empty="Sin filas."
      />,
    );
    expect(screen.getByRole("table")).toBeTruthy();
    expect(screen.getAllByRole("row")).toHaveLength(3);
  });

  it("en el celular es una lista de tarjetas: título, dato al lado, renglones y botones", () => {
    simulateNarrowScreen();
    render(
      <DataList
        caption="Ejemplo"
        columns={columns}
        rows={rows}
        rowKey={(row) => row.id}
        empty="Sin filas."
      />,
    );
    expect(screen.queryByRole("table")).toBeNull();
    const items = within(screen.getByRole("list", { name: "Ejemplo" })).getAllByRole("listitem");
    expect(items).toHaveLength(2);
    const first = within(items[0] as HTMLElement);
    expect(first.getByText("Uno").className).toBe("card-list__title");
    expect(first.getByText("09 dic 2026").className).toBe("card-list__aside");
    expect(first.getByText("Total").tagName).toBe("DT");
    expect(first.getByText("10").tagName).toBe("DD");
    expect(first.queryByText("no se ve")).toBeNull();
    // El encabezado «Acciones» no se repite: los botones van solos al pie.
    expect(first.queryByText("Acciones")).toBeNull();
    expect(first.getByRole("button", { name: "Editar Uno" })).toBeTruthy();
  });

  it("en el celular, una tarjeta propia se abre tocándola", () => {
    simulateNarrowScreen();
    render(
      <MemoryRouter>
        <DataList
          caption="Ejemplo"
          columns={columns}
          rows={rows}
          rowKey={(row) => row.id}
          empty="Sin filas."
          renderCard={(row) => <span>Tarjeta de {row.name}</span>}
          cardLink={(row) => `/detalle/${row.id}`}
        />
      </MemoryRouter>,
    );
    const link = screen.getByRole("link", { name: "Tarjeta de Dos" });
    expect(link.getAttribute("href")).toBe("/detalle/2");
  });

  it("en el celular, sin filas solo muestra el texto que lo explica", () => {
    simulateNarrowScreen();
    render(
      <DataList
        caption="Ejemplo"
        columns={columns}
        rows={[]}
        rowKey={(row) => row.id}
        empty="Sin filas."
      />,
    );
    expect(screen.getByRole("region", { name: "Ejemplo" }).textContent).toBe("Sin filas.");
  });
});

describe("Money", () => {
  it("muestra el importe con formato y cifras tabulares", () => {
    render(<Money cents={123456} />);
    const amount = screen.getByText("$1,234.56");
    expect(amount.className).toBe("amount");
  });

  it("con color distingue a favor y en contra, y el signo sigue escrito", () => {
    render(
      <>
        <Money
          cents={5000}
          colored
        />
        <Money
          cents={-5000}
          colored
        />
        <Money
          cents={0}
          colored
        />
      </>,
    );
    expect(screen.getByText("$50.00").className).toContain("amount--positive");
    expect(screen.getByText("-$50.00").className).toContain("amount--negative");
    expect(screen.getByText("$0.00").className).toBe("amount");
  });

  it("muestra la moneda cuando no es la del espacio", () => {
    render(
      <Money
        cents={4500}
        currency="USD"
      />,
    );
    expect(screen.getByText("US$45.00")).toBeTruthy();
  });
});

describe("LoadMore", () => {
  it("no dibuja nada cuando ya no hay más páginas", () => {
    const { container } = render(
      <LoadMore
        hasMore={false}
        loadingMore={false}
        error={null}
        onLoadMore={() => undefined}
      />,
    );
    expect(container.textContent).toBe("");
  });

  it("pide la página siguiente al pulsar el botón", () => {
    const onLoadMore = vi.fn();
    render(
      <LoadMore
        hasMore
        loadingMore={false}
        error={null}
        onLoadMore={onLoadMore}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Cargar más" }));
    expect(onLoadMore).toHaveBeenCalledTimes(1);
  });
});

describe("DateTimeText", () => {
  it("separa la fecha de la hora para que la hora pase de renglón sin partir ninguna", () => {
    const instant = "2026-12-16T14:37:00Z";
    const { container } = render(<DateTimeText instant={instant} />);
    const parts = Array.from(container.querySelectorAll(".nowrap")).map((part) => part.textContent);
    expect(parts).toHaveLength(2);
    expect(container.textContent).toBe(formatDateTime(instant));
    expect(parts[0]).toMatch(/^\d{2} [a-z]{3} \d{4},$/);
    expect(parts[1]).toMatch(/^\d{2}:\d{2}$/);
  });

  it("sin instante muestra la raya de «sin valor»", () => {
    const { container } = render(<DateTimeText instant={null} />);
    expect(container.textContent).toBe(NO_VALUE);
  });
});

describe("ThemeSelect", () => {
  it("aplica y guarda el tema elegido", () => {
    render(<ThemeSelect />);
    const system = screen.getByRole("button", { name: "Sistema" });
    const dark = screen.getByRole("button", { name: "Oscuro" });
    expect(system.getAttribute("aria-pressed")).toBe("true");

    fireEvent.click(dark);

    expect(dark.getAttribute("aria-pressed")).toBe("true");
    expect(system.getAttribute("aria-pressed")).toBe("false");
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
  });

  it("arranca con el tema que ya estaba guardado", () => {
    window.localStorage.setItem(THEME_STORAGE_KEY, "light");
    render(<ThemeSelect />);
    expect(screen.getByRole("button", { name: "Claro" }).getAttribute("aria-pressed")).toBe("true");
  });
});

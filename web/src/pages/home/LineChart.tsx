import { type KeyboardEvent, type PointerEvent, useState } from "react";

import { formatMonth } from "../../lib/dates";
import { formatMoney } from "../../lib/format";
import { axisTicks, compactMoney, shortMonth } from "./chartScale";
import { useWidth } from "./useWidth";

/** Márgenes del área de trazo, en píxeles: a la izquierda van las cifras del eje. */
const PAD = { top: 12, right: 12, bottom: 24, left: 52 };

/** Ancho con el que se dibuja antes de medir el contenedor. */
const FALLBACK_WIDTH = 320;

/** Separación entre la línea vertical y el globo de datos, que va a su lado para no tapar el punto. */
const TIP_GAP = 8;

/** Propiedades de LineChart. */
interface LineChartProps {
  /** Qué se grafica; lo leen los lectores de pantalla al llegar a la gráfica. */
  label: string;
  /** Meses «AAAA-MM» del eje horizontal, del más antiguo al más reciente. */
  months: ReadonlyArray<string>;
  /** Importe en centavos de cada mes. */
  values: ReadonlyArray<number>;
  /**
   * Máximo del eje vertical en centavos. Varias gráficas con el mismo máximo se comparan a simple
   * vista; si un valor lo pasa, el eje crece para cubrirlo.
   */
  high: number;
  /** Moneda base, la de los importes. */
  currency: string;
  /** Alto del área de trazo, sin los ejes. */
  height?: number;
}

/** Limita un número a un intervalo. */
function clamp(value: number, low: number, high: number): number {
  return Math.min(Math.max(value, low), high);
}

/**
 * Gráfica de línea de un solo tono para la evolución mensual del tablero (D-083): una línea de
 * 2 px con un relleno tenue, la rejilla en líneas finas y el último mes marcado con un punto. Al
 * pasar el puntero (o con las flechas del teclado, una vez enfocada) una línea vertical marca el
 * mes más cercano y un globo dice su importe. El dibujo es decorativo para los lectores de
 * pantalla: los mismos datos están en la tabla de la tarjeta, así que el globo nunca es la única
 * forma de leer un valor.
 */
export function LineChart({ label, months, values, high, currency, height = 120 }: LineChartProps) {
  const [measure, width] = useWidth<HTMLDivElement>(FALLBACK_WIDTH);
  const [active, setActive] = useState<number | null>(null);
  const count = months.length;
  const last = count - 1;
  const ticks = axisTicks(Math.min(0, ...values), Math.max(high, ...values));
  const bottom = ticks[0] ?? 0;
  const top = ticks[ticks.length - 1] ?? 1;
  const plotWidth = Math.max(width - PAD.left - PAD.right, 1);
  const stepX = count > 1 ? plotWidth / last : plotWidth;
  const totalHeight = PAD.top + height + PAD.bottom;

  const x = (index: number) => PAD.left + (count > 1 ? index * stepX : plotWidth / 2);
  const y = (value: number) => PAD.top + ((top - value) / (top - bottom || 1)) * height;
  const line = values
    .map(
      (value, index) => `${index === 0 ? "M" : "L"}${x(index).toFixed(1)},${y(value).toFixed(1)}`,
    )
    .join(" ");
  const area = `${line} L${x(last).toFixed(1)},${y(0).toFixed(1)} L${x(0).toFixed(1)},${y(0).toFixed(1)} Z`;

  /** Marca el mes más cercano al puntero. */
  function pick(event: PointerEvent<SVGRectElement>) {
    const box = event.currentTarget.getBoundingClientRect();
    const offset = event.clientX - box.left - stepX / 2;
    setActive(clamp(Math.round(offset / stepX), 0, last));
  }

  /** Con el mouse, el globo se va al salir; con el dedo se queda hasta tocar otra cosa. */
  function leave(event: PointerEvent<SVGRectElement>) {
    if (event.pointerType === "mouse") {
      setActive(null);
    }
  }

  /** Recorre los meses con las flechas, Inicio y Fin. */
  function move(event: KeyboardEvent<HTMLDivElement>) {
    const current = active ?? last;
    const targets: Record<string, number> = {
      ArrowLeft: current - 1,
      ArrowRight: current + 1,
      Home: 0,
      End: last,
    };
    const target = targets[event.key];
    if (target !== undefined) {
      event.preventDefault();
      setActive(clamp(target, 0, last));
    }
  }

  const shownValue = active === null ? undefined : values[active];
  const shownMonth = active === null ? undefined : months[active];
  // El globo va a la derecha de la línea vertical en la mitad izquierda y a su izquierda en la
  // otra mitad: así nunca tapa el punto marcado ni se sale de la gráfica.
  const tipX = x(active ?? last);
  const tipOnLeft = tipX > width / 2;
  return (
    <div
      ref={measure}
      className="line-chart"
      role="group"
      tabIndex={0}
      aria-label={`${label}. Usa las flechas para leer cada mes.`}
      onKeyDown={move}
      onFocus={() => setActive(last)}
      onBlur={() => setActive(null)}
    >
      <svg
        width={width}
        height={totalHeight}
        aria-hidden="true"
        focusable="false"
      >
        {ticks.map((tick) => (
          <g key={tick}>
            <line
              className={tick === 0 ? "line-chart__base" : "line-chart__grid"}
              x1={PAD.left}
              x2={width - PAD.right}
              y1={y(tick)}
              y2={y(tick)}
            />
            <text
              className="line-chart__tick"
              x={PAD.left - 8}
              y={y(tick)}
              dy="0.32em"
              textAnchor="end"
            >
              {compactMoney(tick)}
            </text>
          </g>
        ))}
        {months.map((month, index) => (
          <text
            key={month}
            className="line-chart__tick"
            x={x(index)}
            y={totalHeight - 6}
            textAnchor={index === 0 && count > 1 ? "start" : index === last ? "end" : "middle"}
          >
            {shortMonth(month)}
          </text>
        ))}
        <path
          className="line-chart__area"
          d={area}
        />
        <path
          className="line-chart__line"
          d={line}
        />
        {active !== null && (
          <line
            className="line-chart__cross"
            x1={x(active)}
            x2={x(active)}
            y1={PAD.top}
            y2={PAD.top + height}
          />
        )}
        <circle
          className="line-chart__dot"
          cx={x(active ?? last)}
          cy={y(values[active ?? last] ?? 0)}
          r={4}
        />
        <rect
          className="line-chart__hit"
          x={PAD.left - stepX / 2}
          y={0}
          width={plotWidth + stepX}
          height={totalHeight}
          onPointerDown={pick}
          onPointerMove={pick}
          onPointerLeave={leave}
        />
      </svg>
      <div
        className={tipOnLeft ? "line-chart__tip line-chart__tip--left" : "line-chart__tip"}
        aria-live="polite"
        hidden={active === null}
        style={{ left: tipOnLeft ? tipX - TIP_GAP : tipX + TIP_GAP }}
      >
        {shownValue !== undefined && shownMonth !== undefined && (
          <>
            <strong>{formatMoney(shownValue, currency, currency)}</strong>
            <span>{formatMonth(shownMonth)}</span>
          </>
        )}
      </div>
    </div>
  );
}

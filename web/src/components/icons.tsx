// Iconos de la interfaz, dibujados a mano como SVG de trazo sobre una cuadrícula de 24. Son
// pocos y sencillos, así que no hace falta una biblioteca de iconos. Toman el color del
// texto que los rodea y son decorativos: el nombre de la acción siempre va en texto.

import type { ReactNode } from "react";

/** Propiedades comunes de los iconos. */
export interface IconProps {
  /** Lado del icono en píxeles. */
  size?: number;
}

/** Componente de cualquiera de los iconos. */
export type IconComponent = (props: IconProps) => ReactNode;

/** Propiedades de Icon. */
interface BaseIconProps extends IconProps {
  children: ReactNode;
}

/** Marco común de los iconos: tamaño, trazo y color. */
function Icon({ size = 24, children }: BaseIconProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {children}
    </svg>
  );
}

/** Casa: Inicio. */
export function HomeIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M3 11l9-7 9 7" />
      <path d="M5 10v10h5v-6h4v6h5V10" />
    </Icon>
  );
}

/** Lista: Movimientos. */
export function ListIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M8 6h13M8 12h13M8 18h13" />
      <path d="M3 6h.01M3 12h.01M3 18h.01" />
    </Icon>
  );
}

/** Signo de más: Capturar. */
export function PlusIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 5v14M5 12h14" />
    </Icon>
  );
}

/** Tarjeta bancaria: Tarjetas. */
export function CardIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <rect
        x="2"
        y="5"
        width="20"
        height="14"
        rx="2"
      />
      <path d="M2 10h20" />
    </Icon>
  );
}

/** Tres puntos: Más. */
export function MoreIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M5 12h.01M12 12h.01M19 12h.01" />
    </Icon>
  );
}

/** Persona: Mi cuenta. */
export function UserIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle
        cx="12"
        cy="8"
        r="4"
      />
      <path d="M4 21a8 8 0 0 1 16 0" />
    </Icon>
  );
}

/** Escudo: panel de administración. */
export function ShieldIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6l8-3z" />
    </Icon>
  );
}

/** Puerta con flecha: cerrar sesión. */
export function LogoutIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
      <path d="M16 17l5-5-5-5" />
      <path d="M21 12H9" />
    </Icon>
  );
}

/** Ojo: mostrar la contraseña. */
export function EyeIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M1 12s4-7 11-7 11 7 11 7-4 7-11 7S1 12 1 12z" />
      <circle
        cx="12"
        cy="12"
        r="3"
      />
    </Icon>
  );
}

/** Ojo tachado: ocultar la contraseña. */
export function EyeOffIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M3 3l18 18" />
      <path d="M10.6 5.1A10.9 10.9 0 0 1 12 5c7 0 11 7 11 7a18.6 18.6 0 0 1-3.2 4" />
      <path d="M6.7 6.7C3.2 8.6 1 12 1 12s4 7 11 7a10.8 10.8 0 0 0 5.3-1.4" />
      <path d="M9.9 9.9a3 3 0 0 0 4.2 4.2" />
    </Icon>
  );
}

/** Cruz: cerrar. */
export function CloseIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M6 6l12 12M18 6L6 18" />
    </Icon>
  );
}

/** Controles deslizantes: configuración del espacio. */
export function SlidersIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4 6h9M17 6h3M4 12h3M11 12h9M4 18h11M19 18h1" />
      <circle
        cx="15"
        cy="6"
        r="2"
      />
      <circle
        cx="9"
        cy="12"
        r="2"
      />
      <circle
        cx="17"
        cy="18"
        r="2"
      />
    </Icon>
  );
}

/** Hoja con renglones: bitácora. */
export function LogIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M6 3h9l4 4v14H6z" />
      <path d="M9 10h7M9 14h7M9 18h4" />
    </Icon>
  );
}

/** Dos personas: configuración del cliente (sus usuarios y espacios). */
export function UsersIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <circle
        cx="9"
        cy="8"
        r="3.5"
      />
      <path d="M2.5 20a6.5 6.5 0 0 1 13 0" />
      <path d="M16 4.6a3.5 3.5 0 0 1 0 6.8" />
      <path d="M18 14.3a6.5 6.5 0 0 1 3.5 5.7" />
    </Icon>
  );
}

/** Cartera: las cuentas de débito y el efectivo. */
export function WalletIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4 7h14a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7z" />
      <path d="M4 7l11-3v3" />
      <circle
        cx="16"
        cy="13.5"
        r="1"
      />
    </Icon>
  );
}

/** Flecha que entra: los ingresos. */
export function IncomeIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 4v11" />
      <path d="M7 10l5 5 5-5" />
      <path d="M5 20h14" />
    </Icon>
  );
}

/** Hoja con una flecha que sube: importar estados de cuenta. */
export function UploadIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
      <path d="M14 3v5h5" />
      <path d="M12 18v-6" />
      <path d="M9 15l3-3 3 3" />
    </Icon>
  );
}

/** Bandeja con una marca: los movimientos «Por identificar». */
export function InboxIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4 13l2.5-8h11L20 13" />
      <path d="M4 13v6h16v-6h-5a3 3 0 0 1-6 0z" />
    </Icon>
  );
}

/** Hoja con renglones y un sello: los CFDI (facturas electrónicas). */
export function FileIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
      <path d="M14 3v5h5" />
      <path d="M9 12h6" />
      <path d="M9 16h3" />
      <circle
        cx="15.5"
        cy="16.5"
        r="1.5"
      />
    </Icon>
  );
}

/** Dos flechas en círculo: los gastos fijos que se repiten. */
export function RepeatIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M17 2l3 3-3 3" />
      <path d="M4 11V9a4 4 0 0 1 4-4h12" />
      <path d="M7 22l-3-3 3-3" />
      <path d="M20 13v2a4 4 0 0 1-4 4H4" />
    </Icon>
  );
}

/** Gota: las fugas de dinero del mes. */
export function DropIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M12 2.5s6 6.5 6 11a6 6 0 0 1-12 0c0-4.5 6-11 6-11z" />
    </Icon>
  );
}

/** Medidor: los topes de gasto por categoría. */
export function GaugeIcon(props: IconProps) {
  return (
    <Icon {...props}>
      <path d="M4 18a8 8 0 1 1 16 0" />
      <path d="M12 18l4-5" />
    </Icon>
  );
}

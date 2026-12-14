import logoForLight from "../assets/marca/logo-claro.svg";
import logoForDark from "../assets/marca/logo-oscuro.svg";

/** Propiedades de Logo. */
interface LogoProps {
  /** Tamaño: el normal de las barras o el grande de las pantallas de acceso. */
  size?: "normal" | "large";
}

/**
 * Logotipo de Konto. Trae las dos versiones de la marca, para fondo claro y para fondo
 * oscuro; los estilos (layout.css) muestran la que corresponde al tema.
 */
export function Logo({ size = "normal" }: LogoProps) {
  return (
    <span className={size === "large" ? "logo logo--large" : "logo"}>
      <img
        className="logo__image logo__image--light"
        src={logoForLight}
        alt="Konto"
        width={1150}
        height={355}
      />
      <img
        className="logo__image logo__image--dark"
        src={logoForDark}
        alt="Konto"
        width={1150}
        height={355}
      />
    </span>
  );
}

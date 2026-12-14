import { Card } from "../../components/Card";
import { ThemeSelect } from "../../components/ThemeSelect";

/** Apariencia: el selector manual de tema claro u oscuro (sección 15.1). */
export function AppearanceSection() {
  return (
    <Card title="Apariencia">
      <p className="muted">
        Por omisión Konto sigue el tema de tu dispositivo. La elección se guarda solo en este
        navegador.
      </p>
      <div>
        <ThemeSelect />
      </div>
    </Card>
  );
}

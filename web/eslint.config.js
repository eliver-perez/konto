// Reglas de ESLint del frontend: las recomendadas de JavaScript, de TypeScript y de los
// hooks de React. El formato del código lo decide Prettier (npm run format).

import js from "@eslint/js";
import reactHooks from "eslint-plugin-react-hooks";
import globals from "globals";
import tseslint from "typescript-eslint";

export default tseslint.config(
  {
    ignores: ["dist/", "node_modules/"],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  reactHooks.configs.flat.recommended,
  {
    files: ["src/**/*.{ts,tsx}"],
    languageOptions: {
      globals: globals.browser,
    },
  },
  {
    // El service worker corre en su propio contexto: self, caches y clients, sin window.
    files: ["serviceWorker/**/*.js"],
    languageOptions: {
      globals: globals.serviceworker,
    },
  },
  {
    files: ["*.{js,ts}", "build/**/*.ts", "scripts/**/*.mjs", "public/**/*.js"],
    languageOptions: {
      globals: {
        ...globals.node,
        ...globals.browser,
      },
    },
  },
);

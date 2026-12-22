import { dirname } from "path";
import { fileURLToPath } from "url";
import { FlatCompat } from "@eslint/eslintrc";

const __filename = fileURLToPath(import.meta.url);
const __dirname = dirname(__filename);

const compat = new FlatCompat({
  baseDirectory: __dirname,
});

const EFFECTS = "^use(Layout|Insertion)?Effect$";
const NO_EFFECT = "ห้ามใช้ useEffect: ดูทางเลือกใน CLAUDE.md";

const eslintConfig = [
  ...compat.extends("next/core-web-vitals", "next/typescript"),
  {
    rules: {
      "no-restricted-syntax": ["error",
        { selector: `ImportDeclaration[source.value='react'] ImportSpecifier[imported.name=/${EFFECTS}/]`, message: NO_EFFECT },
        { selector: `MemberExpression[property.name=/${EFFECTS}/]`, message: NO_EFFECT },
      ],
    },
  },
  {
    // Written before the rule. Take a file off this list once it no longer needs an effect, and never add one.
    files: [
      "src/app/login/page.tsx",
      "src/app/q/*/page.tsx",
      "src/app/report/page.tsx",
      "src/app/work-orders/*/page.tsx",
      "src/components/AppProvider.tsx",
      "src/components/Shell.tsx",
      "src/lib/useLoad.ts",
    ],
    rules: { "no-restricted-syntax": "off" },
  },
  {
    ignores: [
      "node_modules/**",
      ".next/**",
      "out/**",
      "build/**",
      "next-env.d.ts",
      "test-results/**",
      "playwright-report/**",
    ],
  },
];

export default eslintConfig;

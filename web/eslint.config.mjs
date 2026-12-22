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

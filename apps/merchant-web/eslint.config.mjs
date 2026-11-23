import { defineConfig, globalIgnores } from "eslint/config";
import nextVitals from "eslint-config-next/core-web-vitals";
import nextTs from "eslint-config-next/typescript";

const merchantOnly = ["account", "assets", "workspaces", "auth/merchant-boundary", "auth/join-workspace", "auth/invited-registration"]

const eslintConfig = defineConfig([
  ...nextVitals,
  ...nextTs,
  // Admin and merchant consoles share one build but must not import each other's code.
  {
    files: ["app/admin/**", "components/admin/**"],
    rules: {
      "no-restricted-imports": ["error", { patterns: [{ group: merchantOnly.flatMap(path => [`@/components/${path}`, `@/components/${path}/**`, `**/components/${path}`, `**/components/${path}/**`]), message: "后台代码不得引用商家端业务组件。" }] }],
    },
  },
  {
    files: ["app/(merchant)/**", ...merchantOnly.map(path => `components/${path}/**`), ...merchantOnly.map(path => `components/${path}.tsx`)],
    rules: {
      "no-restricted-imports": ["error", { patterns: [{ group: ["@/components/admin", "@/components/admin/**", "**/components/admin", "**/components/admin/**", "@/app/admin/**", "**/app/admin/**"], message: "商家端代码不得引用后台组件。" }] }],
    },
  },
  // Override default ignores of eslint-config-next.
  globalIgnores([
    // Default ignores of eslint-config-next:
    ".next/**",
    "out/**",
    "build/**",
    "next-env.d.ts",
  ]),
]);

export default eslintConfig;

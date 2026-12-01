import { defineConfig, globalIgnores } from "eslint/config";
import nextVitals from "eslint-config-next/core-web-vitals";
import nextTs from "eslint-config-next/typescript";

const userOnly = ["account", "assets", "workspaces", "auth/user-boundary", "auth/join-workspace", "auth/invited-registration"]

const eslintConfig = defineConfig([
  ...nextVitals,
  ...nextTs,
  // Admin and user consoles share one build but must not import each other's code.
  {
    files: ["app/**/(admin)/**", "components/admin/**"],
    rules: {
      "no-restricted-imports": ["error", { patterns: [{ group: userOnly.flatMap(path => [`@/components/${path}`, `@/components/${path}/**`, `**/components/${path}`, `**/components/${path}/**`]), message: "后台代码不得引用用户端业务组件。" }] }],
    },
  },
  {
    files: ["app/**/(user)/app/**", ...userOnly.map(path => `components/${path}/**`), ...userOnly.map(path => `components/${path}.tsx`)],
    rules: {
      "no-restricted-imports": ["error", { patterns: [{ group: ["@/components/admin", "@/components/admin/**", "**/components/admin", "**/components/admin/**", "@/app/**/(admin)/**", "**/app/**/(admin)/**"], message: "用户端代码不得引用后台组件。" }] }],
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

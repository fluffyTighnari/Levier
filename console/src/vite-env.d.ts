/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_LEVIER_DOCS_URL?: string;
  readonly VITE_LEVIER_GITHUB_URL?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}

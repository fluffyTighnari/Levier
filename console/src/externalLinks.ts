const docs = import.meta.env.VITE_LEVIER_DOCS_URL ?? "https://fluffytighnari.github.io/Levier/docs/";
const github = import.meta.env.VITE_LEVIER_GITHUB_URL ?? "https://github.com/fluffyTighnari/levier";

function normalize(value: string): string {
  return value.trim();
}

export const externalLinks = {
  docs: normalize(docs),
  github: normalize(github)
} as const;

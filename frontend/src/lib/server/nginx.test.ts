import { describe, expect, it } from "vitest";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

// The backend takes the client's address from X-Forwarded-For when the request comes from nginx,
// and nginx passes a client's header on unchanged unless the location sets it. So every location
// that reaches the backend must overwrite it with the address nginx sees.
function locations(text: string): { path: string; body: string }[] {
  const found: { path: string; body: string }[] = [];
  const re = /^[ \t]*location\s+([^{\n]+)\{/gm;
  let m: RegExpExecArray | null;
  while ((m = re.exec(text)) !== null) {
    let depth = 1;
    let i = re.lastIndex;
    while (i < text.length && depth > 0) {
      if (text[i] === "{") depth++;
      if (text[i] === "}") depth--;
      i++;
    }
    found.push({ path: m[1].trim(), body: text.slice(re.lastIndex, i - 1) });
  }
  return found;
}

describe("nginx in front of the backend", () => {
  const files: [string, string][] = [
    ["../nginx.conf", "proxy_set_header X-Forwarded-For $remote_addr;"],
    [
      "../docker-compose.local.yml",
      "proxy_set_header X-Forwarded-For $$remote_addr;",
    ],
  ];
  for (const [file, overwrite] of files) {
    const text = readFileSync(resolve(process.cwd(), file), "utf8");
    const all = locations(text);

    it(`${file}: every backend location overwrites the client's address`, () => {
      const backend = all.filter((l) =>
        /proxy_pass\s+http:\/\/backend/.test(l.body),
      );
      expect(backend.length).toBeGreaterThan(1);
      for (const l of backend) {
        expect(l.body, `location ${l.path}`).toContain(overwrite);
      }
    });

    it(`${file}: no location but /api and /health reaches the backend`, () => {
      const paths = all
        .filter((l) => /proxy_pass\s+http:\/\/backend/.test(l.body))
        .map((l) => l.path)
        .sort();
      expect(paths).toEqual(["/api", "= /health"]);
    });
  }
});

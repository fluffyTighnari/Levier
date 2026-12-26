# TypeScript conformance runner

Consumes the language-neutral fixtures in `contracts/sdk/conformance/` and the
SDK protocol goldens. It does not define semantics; `docs/specs/SDK_PARADIGM.md`
and `contracts/sdk/` are the source of truth.

```sh
cd sdk/typescript
npm run build
npm run conformance -- --side app --tier G0
npm run conformance -- --side runtime --tier G1
```

Defaults: `--side all --tier all` (G0 + G1). `G0` cases may never be skipped;
`G1` skips must be declared in `sdk/typescript/README.md` and passed to
`ConformanceRunner` as `declaredSkips`.

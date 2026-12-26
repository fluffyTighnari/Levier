import { runAppSuite } from "./app-suite.js";
import { CONFORMANCE_HELP, ConformanceRunner, parseConformanceArgs } from "./runner.js";
import { runRuntimeSuite } from "./runtime-suite.js";

const args = parseConformanceArgs(process.argv.slice(2));
if (args.help) {
  console.log(CONFORMANCE_HELP);
} else {
  const runner = new ConformanceRunner({ side: args.side, tier: args.tier });
  if (args.side === "all" || args.side === "app") {
    await runAppSuite(runner);
  }
  if (args.side === "all" || args.side === "runtime") {
    await runRuntimeSuite(runner);
  }
  console.log(runner.format());
  const summary = runner.summary();
  if (summary.failed > 0) {
    process.exitCode = 1;
  }
}

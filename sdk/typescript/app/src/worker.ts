/** Worker-thread script used by LevierApp worker-executed sync tools. */
export const WORKER_SCRIPT = String.raw`
const { parentPort } = require("node:worker_threads");

parentPort.on("message", async (message) => {
  if (!message || message.type !== "run") return;
  const { taskId, source, args, context, sab } = message;
  const cancel = new Int32Array(sab);
  const workerContext = {
    invocation_id: context.invocation_id,
    run_id: context.run_id,
    correlation_id: context.correlation_id,
    get cancelled() {
      return Atomics.load(cancel, 0) !== 0;
    },
    wait(timeoutSeconds) {
      if (Atomics.load(cancel, 0) !== 0) return true;
      if (timeoutSeconds === undefined) {
        Atomics.wait(cancel, 0, 0);
        return Atomics.load(cancel, 0) !== 0;
      }
      const ms = Math.max(0, Number(timeoutSeconds) * 1000);
      const result = Atomics.wait(cancel, 0, 0, ms);
      return result === "ok" || Atomics.load(cancel, 0) !== 0;
    },
    progress(value) {
      try {
        parentPort.postMessage({ type: "progress", taskId, value });
        return true;
      } catch {
        return false;
      }
    },
  };
  try {
    const fn = (0, eval)("(" + source + ")");
    if (typeof fn !== "function") {
      throw new TypeError("worker tool handler did not evaluate to a function");
    }
    const value = await fn(args, workerContext);
    parentPort.postMessage({ type: "result", taskId, ok: true, value });
  } catch (error) {
    parentPort.postMessage({
      type: "result",
      taskId,
      ok: false,
      error: {
        name: error && error.name ? String(error.name) : "Error",
        message: error && error.message ? String(error.message) : String(error),
        code: error && error.code ? String(error.code) : "",
        retryable: !!(error && error.retryable),
      },
    });
  }
});
`;

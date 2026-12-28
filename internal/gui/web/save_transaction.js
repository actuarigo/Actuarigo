// One plan per confirmed set of edits. Each write returns api.saveDoc's
// receipt. Keep the returned function for Retry and keep its inputs fixed.
// A reread compares the intended edits and the original file with fresh
// data. Only "unchanged" permits another write. A mismatch stays pending.
export function saveTransaction(steps, current = () => true) {
  const plan = steps.map(step => ({ ...step }));
  const completed = [];
  let approved = false;
  let uncertain = false;
  let running;

  function result(status, detail = "") {
    return {
      status,
      completed: completed.map(item => item.label),
      pending: plan.slice(completed.length).map(step => step.label),
      receipts: completed.map(item => item.receipt),
      message: [...completed.map(item => item.message), detail].filter(Boolean).join(" "),
    };
  }

  async function run() {
    if (!approved) {
      for (const step of plan) {
        if (step.approve && !(await step.approve())) {
          return result("canceled", "Canceled. No files were written.");
        }
      }
      approved = true;
    }

    while (completed.length < plan.length) {
      const step = plan[completed.length];
      const { label } = step;
      const unknown = () => result("unknown", label + " save unconfirmed. Check the file before retrying.");
      let receipt, verified = false;
      if (uncertain) {
        let state;
        try {
          state = await step.reread?.();
        } catch {
          return unknown();
        }
        if (state === "applied" || state?.applied) {
          verified = true;
          receipt = state.receipt || null;
        } else if (state !== "unchanged") return unknown();
        uncertain = false;
      }

      if (!verified) {
        if (!current()) return result("edited");
        try {
          receipt = await step.write();
        } catch (err) {
          // A transport error can arrive after the server has written.
          if (err?.status >= 400 && err.status < 500) receipt = refusal(err.message);
        }
      }
      const reason = Array.isArray(receipt?.errors) ? receipt.errors.join(" ") : "";
      if (receipt?.saved === false && receipt.ok === false) {
        return result("refused", [label + " not saved.", reason].filter(Boolean).join(" "));
      }
      if (!verified && (receipt?.saved !== true || typeof receipt.ok !== "boolean")) {
        uncertain = true;
        return unknown();
      }
      const message = !receipt ? label + " verified on disk." : receipt.ok ? label + " saved." :
        [label + " saved with issues.", reason].filter(Boolean).join(" ");
      completed.push({ label, receipt, message });
      step.done?.(receipt);
    }
    return result(completed.some(item => item.receipt?.ok === false) ? "diagnostics" : "saved");
  }

  // Two clicks during confirmation, writing or reconciliation share one run.
  return () => {
    if (!running) running = run().finally(() => { running = undefined; });
    return running;
  };
}

export function refusal(message) {
  return { ok: false, saved: false, errors: [message] };
}

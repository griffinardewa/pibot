import { pathToFileURL } from "node:url";
import { setTimeout as sleep } from "node:timers/promises";

async function serviceStates(base) {
  const response = await fetch(base + "/api/system/health", {
    cache: "no-store", signal: AbortSignal.timeout(10000),
  });
  const { extra } = await response.json();
  return {
    "API Go": response.ok,
    Database: Boolean(extra?.db_ready),
    "Layanan WhatsApp": Boolean(extra?.services?.whatsapp),
    "Layanan Telegram": Boolean(extra?.services?.telegram),
    "Event bus": Boolean(extra?.services?.eventBusConnected),
  };
}

export async function checkHealth(base, { waitMs = 0 } = {}) {
  const deadline = Date.now() + waitMs;
  for (;;) {
    try {
      const states = await serviceStates(base);
      const ready = Object.values(states).every(Boolean);
      if (ready || Date.now() >= deadline) {
        console.table(states);
        return ready;
      }
    } catch (error) {
      if (Date.now() >= deadline) throw error;
    }
    await sleep(3500);
  }
}

if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  const url = "http://127.0.0.1:" + (process.env.PORT || "5175");
  if (!await checkHealth(url)) process.exitCode = 1;
}

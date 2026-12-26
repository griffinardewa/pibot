import { execFileSync, spawn } from "node:child_process";
import { mkdir } from "node:fs/promises";
import { existsSync } from "node:fs";
import { createConnection } from "node:net";
import { resolve } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { createServer } from "../server.mjs";
import { checkHealth } from "./health.mjs";

const host = "127.0.0.1";
const port = Number(process.env.PORT || 5175);
const root = resolve("..");
const services = [
  { name: "api", port: 3000, source: "./Website/api/cmd" },
  { name: "telegram", port: 3002, source: "./Telegram/cmd" },
  { name: "wa", port: 3001, source: "./Whatsapp/cmd/bot" },
  { name: "owner", port: 3003, source: "./Owner/api/cmd", owner: true },
];

function listening(port) {
  return new Promise(resolve => {
    const socket = createConnection({ host, port });
    socket.once("connect", () => { socket.destroy(); resolve(true); });
    socket.once("error", () => resolve(false));
  });
}

if (process.env.PIBOT_API_URL) throw Error("Gunakan npm start untuk alamat API khusus.");
if (await listening(port)) throw Error("Port website sudah digunakan " + port);
await mkdir(".runtime", { recursive: true });
const running = process.platform === "win32"
  ? execFileSync("tasklist", ["/FO", "CSV", "/NH"], { encoding: "utf8", windowsHide: true }).toLowerCase() : "";

for (const item of services) {
  const name = "pibot-" + item.name;
  if (await listening(item.port) || running.includes('"' + name + '.exe"') ||
      (item.name === "wa" && running.includes('"pibot-wa-fixed.exe"'))) {
    console.log("Memakai proses yang sudah berjalan", name);
    continue;
  }
  if (item.owner) {
    const ownerWeb=resolve(root,"Owner","web");
    await mkdir(resolve(root,"Owner",".runtime"),{recursive:true});
    const npm=process.env.npm_execpath;
    if (!npm) throw Error("Jalankan melalui npm run start:all.");
    if (!existsSync(resolve(ownerWeb,"node_modules","vite"))) execFileSync(process.execPath,[npm,"ci"],{cwd:ownerWeb,stdio:"inherit",windowsHide:true});
    execFileSync(process.execPath,[npm,"run","build"],{cwd:ownerWeb,stdio:"inherit",windowsHide:true});
  }
  item.bin = resolve(item.owner ? "../Owner/.runtime" : ".runtime", name + (process.platform === "win32" ? ".exe" : ""));
  console.log("Membangun", name);
  execFileSync("go", ["build", "-trimpath", "-ldflags=-s -w", "-o", item.bin, item.source], { cwd: root, windowsHide: true, stdio: "inherit" });
}
const children = [];
process.on("exit", () => {
  for (const child of children) if (child.exitCode === null) child.kill();
});
process.once("SIGINT", () => process.exit(0));
process.once("SIGTERM", () => process.exit(0));

for (const item of services) {
  if (item.bin && !(await listening(item.port))) {
    const child = spawn(item.bin, [], { cwd: root, windowsHide: true, stdio: "inherit" });
    children.push(child);
    child.on("exit", code => console.warn("Layanan berhenti", item.name, code));
  }
  if (item.name !== "api") continue;
  const deadline = Date.now() + 30000;
  while (!(await listening(item.port))) {
    if (Date.now() > deadline) throw Error("API belum siap. Periksa konfigurasi database dan log API.");
    await sleep(400);
  }
}
const url = await createServer().listen({ host, port });
console.log("Website", url, "\nDashboard", url + "/dashboard.html");
console.log("Kesehatan layanan", url + "/api/system/health");
console.log("Owner Panel", "http://127.0.0.1:3003");
console.log("Tekan Ctrl+C untuk menghentikan layanan yang dimulai di sini.");
console.log("Menunggu kesiapan layanan dan respons pertama Telegram...");
try {
  if (!await checkHealth(url, { waitMs: 60000 })) console.warn("Sebagian layanan belum siap. Periksa log dan ulangi npm run health.");
} catch (error) {
  console.warn("Status layanan belum dapat dibaca.", error.message);
}

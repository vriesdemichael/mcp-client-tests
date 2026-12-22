// What the drivers written in Node do about a press that opens a link: they
// see whether the client asks the person first, choose as the step says, and
// keep what they saw for the record. The address itself is kept by the
// system's stand-in browser (xdg-open, in this folder).
import fs from "node:fs";

const OPENED = "/out/opened.jsonl";
export const openedCount = () => {
  try {
    return fs.readFileSync(OPENED, "utf8").split("\n").filter(Boolean).length;
  } catch {
    return 0;
  }
};

const until = async (check, ms) => {
  const deadline = Date.now() + ms;
  while (Date.now() < deadline) {
    if (await check()) return true;
    await new Promise((r) => setTimeout(r, 100));
  }
  return false;
};

// followLink runs after the press. before is openedCount() from before it,
// time when it was made, step its place from 1, and choice open or cancel.
// dialog and choices are the client's dialog and its buttons, for a client
// that asks; picture takes the press's picture, if it has one, once the
// client has asked or opened the link and before the driver chooses.
export async function followLink({ file, step, time, before, choice, dialog, choices, picture }) {
  const seen = { step, time, asked: false };
  const asks = async () => dialog && (await dialog.isVisible().catch(() => false));
  await until(async () => (await asks()) || openedCount() > before, 15_000);
  seen.asked = Boolean(await asks());
  if (picture) await picture();
  if (seen.asked) {
    try {
      // VS Code can lose a click made as its question appears: the question
      // then stays, and the driver presses again (docs/assumptions.md).
      let gone = false;
      for (let presses = 0; presses < 3 && !gone; presses++) {
        try {
          await choices[choice].click({ timeout: 5_000 });
        } catch (error) {
          if (await asks()) throw error;
        }
        gone = await until(async () => !(await asks()), 4_000);
      }
      seen.chose = choice;
      if (!gone) seen.why = `the client's question stayed after ${choice}, pressed three times`;
      if (choice === "open") await until(() => openedCount() > before, 10_000);
    } catch (error) {
      seen.why = `the driver could not choose ${choice}: ${error.message.split("\n")[0]}`;
    }
  }
  fs.writeFileSync(file, `${JSON.stringify(seen)}\n`);
  return seen;
}

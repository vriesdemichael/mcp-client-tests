// What the drivers written in Node do when the server asks the person a
// question during a call: they see whether the client shows it, answer as
// the scenario says in the client's own form, and keep what they saw for the
// record. The binary finds the question in the server's traffic.
import { execFileSync } from "node:child_process";
import fs from "node:fs";

const CT = "/usr/local/bin/clienttests";

// asked is the first question that the server asked since a time, with the
// client's answer once it gave one, or null.
const asked = (since) => JSON.parse(execFileSync(CT, ["question", "-since", since], { encoding: "utf8" }));

const until = async (check, ms) => {
  const deadline = Date.now() + ms;
  while (Date.now() < deadline) {
    const found = await check();
    if (found) return found;
    await new Promise((r) => setTimeout(r, 200));
  }
  return undefined;
};

// followQuestion runs after the message that has the model call. step is the
// call's place from 1, time when the message was sent, and question the
// scenario's. ended says whether the model has answered, and meanwhile does
// what a call can need before the server is asked, such as allowing it.
// choices are the buttons that give each answer, when the client's form has
// them, and after the buttons that an answer can still ask for once it is
// pressed. fill puts the scenario's values in the form, and picture shows how
// the client asks.
export async function followQuestion({ file, step, time, question, ended, meanwhile = async () => {}, choices, after = {}, fill, picture }) {
  const seen = { step, time, shown: false };
  const shows = async () => {
    for (const button of Object.values(choices)) if (await button.isVisible().catch(() => false)) return true;
    return false;
  };
  const wanted = await until(async () => {
    await meanwhile();
    return asked(time) ?? (ended() && "none");
  }, 90_000);
  if (wanted && wanted !== "none") {
    await until(async () => (await shows()) || asked(time).answer || ended(), 30_000);
    seen.shown = await shows();
    if (seen.shown) {
      try {
        await picture();
        if (question.answer === "accept") await fill(wanted.fields.filter((f) => f.name in (question.values ?? {})).map((f) => ({ ...f, value: question.values[f.name] })));
        const button = choices[question.answer];
        // VS Code sends the form itself once its last choice is made.
        if (question.answer === "accept") await until(async () => asked(time).answer || (await button.isVisible().catch(() => false)), 5_000);
        if (asked(time).answer) {
          seen.chose = question.answer;
        } else if (button && (await button.isVisible())) {
          await button.click({ timeout: 10_000 });
          seen.chose = question.answer;
          await until(async () => {
            for (const next of after[question.answer] ?? []) if (await next.isVisible().catch(() => false)) await next.click({ timeout: 5_000 }).catch(() => {});
            return asked(time).answer || ended();
          }, 15_000);
        }
      } catch (error) {
        seen.why = `the driver could not answer ${question.answer}: ${error.message.split("\n")[0]}`;
      }
    }
  }
  fs.writeFileSync(file, `${JSON.stringify(seen)}\n`);
  console.error(`question ${question.answer}: ${JSON.stringify(seen)}`);
  // The call then stays open for as long as the client waits.
  if (seen.shown && !seen.chose && !seen.why) throw new Error(`the client's question has no way to ${question.answer}`);
}

// What the terminal's driver reads from the lines on the screen, apart from
// the terminal itself, so that lines.test.mjs can test it.

// parts are what a line of a question's form holds, buttons or one field,
// without the mark in front of what the keyboard is on.
export const parts = (line, focus) => line.replace(focus, " ").trim().split(/\s{3,}/);

// labelOf is the field that a part of the form is: the CLI writes the label,
// " *" when the field must be given, and ": " with the value. A label can hold
// ": " itself, and so can a value, so the part is compared with the labels
// that the form has, the longest first.
export const labelOf = (part, labels) => [...labels].sort((a, b) => b.length - a.length)
  .find((label) => part === label || [`${label}:`, `${label} *:`].some((start) => part === start || part.startsWith(`${start} `)));

// offers is whether a suggestion holds the server's value: the value, alone or
// with what follows it in the address.
export const offers = (suggestion, value) => suggestion === value || (suggestion.startsWith(value) && /^[^\p{L}\p{N}_-]/u.test(suggestion.slice(value.length)));

// brings is whether picking a suggestion brings the value and what comes next
// in the step's address, next. The CLI completes a variable by any template
// that fits what is typed so far, and a suggestion ends with that template's
// next text. Where the template ends at the variable, picking the value ends
// the mention there, so it is only right at the end of the step's address.
export const brings = (suggestion, value, next) => suggestion === value + next;

// held is whether lines of the message box hold an address with no white
// space in it but where the CLI broke the line. A space inside it ends the
// mention.
export const held = (lines, address) => {
  const text = [...address].map((c) => c.replace(/[.*+?^${}()|[\]\\]/, "\\$&")).join("(?:\\n\\s*)?");
  return new RegExp(text).test(lines.join("\n"));
};

// Match the API's email normalization without changing account names or passwords.
export function cleanMailbox(value: string) {
  return value
    .replace(/[！-～]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0))
    .replace(/[。｡]/g, ".")
    .replace(/[\u200b\ufeff\u2060\u200e\u200f]/g, "")
    .trim();
}

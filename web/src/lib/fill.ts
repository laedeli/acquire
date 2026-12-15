// Fills the {name} placeholders of a word with values. A value is written as it is:
// the replacer is a function, so `$$`, `$&`, `` $` `` and `$'` in data are never read as patterns.
// A placeholder without a value stays as it is.
export const fill = (template: string, values: Record<string, string | number>): string =>
  template.replace(/\{(\w+)\}/g, (whole, name: string) =>
    Object.prototype.hasOwnProperty.call(values, name) ? String(values[name]) : whole,
  )

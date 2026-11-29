// A search box for the long host lists on the Configuration page (YSF,
// P25, NXDN, M17, DMR masters...): a select with at least searchMin options
// gets a text field that narrows the options it shows.

export type Option = { value: string; label: string };

export const searchMin = 20;

// Only lists of names: a list of numbers (DMR ESSID 01-99) needs no search.
export const searchable = (options: Option[]) => options.filter(o => /[a-z]/i.test(o.label)).length >= searchMin;

export type Filtered = {
  // What the select shows: the matches, and the selected option first when
  // it does not match (so the select keeps showing the stored value).
  options: Option[];
  // The options that match the query (all of them for an empty query).
  matches: Option[];
};

// Every word of the query must occur in the label or the value, in any case
// and any order: "ua 100" finds "YSF10014 - UA-Kyiv - ...".
export function filterOptions(options: Option[], query: string, current: string): Filtered {
  const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return { options, matches: options };
  const matches = options.filter(o => {
    const text = (o.label + ' ' + o.value).toLowerCase();
    return words.every(w => text.includes(w));
  });
  if (matches.some(o => o.value === current)) return { options: matches, matches };
  const kept = options.find(o => o.value === current);
  return { options: kept ? [kept, ...matches] : matches, matches };
}

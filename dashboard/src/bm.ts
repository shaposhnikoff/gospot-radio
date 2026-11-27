// BrandMeister page (#brandmeister): pure helpers for the peer, master and
// talkgroup tables. The board API is panel/brandmeister.go.
import { findGroups } from './hoseline';

export type Master = { value: string; name: string; address: string };
export type Peer = {
  id: number; simplex: boolean; bm: boolean; master: string;
  field: 'dmrMasterHost' | 'dmrMasterHost1'; selected: string; masters: Master[];
};
export type Sub = { slot: number; talkgroup: number };
export type Profile = { id: number; static: Sub[]; dynamic: Sub[] };

// "BM_2341_United_Kingdom" -> { id: "2341", country: "United Kingdom" }.
export function masterParts(name: string): { id: string; country: string } {
  const m = /^BM_([0-9]+)(?:_(.*))?$/.exec(name);
  if (m) return { id: m[1], country: (m[2] ?? '').replace(/_/g, ' ') };
  return { id: '', country: name.replace(/^BM_?/, '').replace(/_/g, ' ') };
}

export function masterLabel(m: Master): string {
  const { id, country } = masterParts(m.name);
  return [id, country].filter(Boolean).join(' ') + (m.address ? ` (${m.address})` : '');
}

// Masters matching a search by ID, country or address ("2341", "united
// kingdom", "2341.master"): every word must be in one of them. An empty
// search matches all.
export function findMasters(masters: Master[], query: string): Master[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return masters.filter(m => {
    const { id, country } = masterParts(m.name);
    const text = `${id} ${country} ${m.address} ${m.name}`.toLowerCase();
    return words.every(w => text.includes(w));
  });
}

// Talkgroups by number or name words, as the Hoseline player searches them.
export const findTalkgroups = findGroups;

// The slots a static subscription may use: 0 on a simplex peer (BrandMeister
// has no timeslots there), TS1 or TS2 on a duplex one.
export function slotOptions(simplex: boolean): { value: number; label: string }[] {
  return simplex ? [{ value: 0, label: '0 (simplex)' }] : [{ value: 1, label: 'TS1' }, { value: 2, label: 'TS2' }];
}

export function slotLabel(slot: number): string {
  return slot === 0 ? '0' : `TS${slot}`;
}

// Subscriptions in slot, then talkgroup order.
export function sortSubs(subs: Sub[] | null | undefined): Sub[] {
  return [...(subs ?? [])].sort((a, b) => a.slot - b.slot || a.talkgroup - b.talkgroup);
}

export function talkgroupNames(catalog: [number, string][]): Map<number, string> {
  return new Map(catalog);
}

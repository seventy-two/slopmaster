/**
 * What the page last drew, shared by every module: the state from the
 * server, what has already been shown (so effects play only for new
 * things) and the K.O. card. Only the setters below change it (an ES
 * module's importers can read its variables but not assign them). This
 * module imports nothing, so it is ready before any other runs.
 */
export let state = null;
export let lastHit = null;   // newest hit already shown (null before the first load)
export let knownItems = null; // item IDs already seen, to mark new loot
export let lastEvent = null; // newest boss event (attack, rage, knockout) already shown

/** Set while act() draws its own result, so effects() doesn't also announce the same items as new loot. */
export let quietLoot = false;

/** The raid boss just killed, for the K.O. card, and until when it shows. */
export let ko = null;

/** setState keeps the state just drawn (draw()). */
export function setState(st) { state = st; }

/** setLastHit marks the newest hit as shown. */
export function setLastHit(id) { lastHit = id; }

/** setLastEvent marks the newest boss event as shown. */
export function setLastEvent(id) { lastEvent = id; }

/** setKnownItems sets the item IDs already seen (null after logging out). */
export function setKnownItems(ids) { knownItems = ids; }

/** setQuietLoot is set while act() draws its own result. */
export function setQuietLoot(on) { quietLoot = on; }

/** setKo shows the K.O. card for a raid boss just killed. */
export function setKo(k) { ko = k; }

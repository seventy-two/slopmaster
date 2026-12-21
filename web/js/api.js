/** Talking to the server: polling the state, actions and logging out. */
import { pin, play } from './pfx.js';
import { $, inView } from './util.js';
import { knownItems, setKnownItems, setQuietLoot, state } from './state.js';
import { artefactEffect, openChest, ramp, standIn, toast } from './fx.js';
import { render } from './app.js';

export const POLL_MS = 15000;
let busy = false;

export async function poll() {
    if (busy || document.hidden) return;
    busy = true;
    try {
        const r = await fetch('/api/state', { cache: 'no-store' });
        if (r.ok) render(await r.json());
    } catch {
        // offline for a moment; try again next time
    } finally {
        busy = false;
    }
}

/** act takes an action on the page and shows what happened. */
export async function act(path, body, from) {
    // Where it was pressed and what on, noted now: the bag is rebuilt when the answer comes back.
    // (Only bag actions: an Exchange call's id is a listing's, not an item's.)
    const used = /^\/api\/(use|sell)$/.test(path) ? state?.me?.items.find((i) => i.id === body.id) : null;
    const tile = from?.closest('.item');
    // The last of something takes its tile (sometimes its whole bag group)
    // away and the page shrinks under the pin: play those mid-window instead.
    const last = used && (used.kind === 'weapon' || used.kind === 'pet'
        || state.me.items.filter((i) => !i.equipped && i.kind === used.kind && i.thing === used.thing).length <= 1);
    const spot = !tile ? null : last ? { x: innerWidth / 2, y: innerHeight * 0.55 } : pin($('.icon', tile) || tile, [0.5, 1]);
    const r = await fetch(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
    });
    const data = await r.json().catch(() => null);
    if (!r.ok) {
        toast(data?.message || 'That didn’t work.', true);
        return;
    }
    const msg = data.message || '';
    toast(msg, /cursed!/i.test(msg));
    // Each effect plays on what it's about if that's in view, otherwise where you pressed.
    const where = (target) => (inView(target) ? target : spot);
    // A "picked up" burst: small on a chip in view, bigger on the tile you pressed.
    const burst = (target, colour, must = true) => {
        const at = where(target);
        play('pickups/collect-burst', at, { px: at === spot ? 2 : 1, palette: ramp(colour), must });
    };
    const life = $('#life'), gear = $('#slots');
    const thing = used?.thing || body.thing;
    // A chest opens after the redraw (below): what came out of it is known now.
    const opened = / held: /.test(msg) && used && spot ? (data.me?.items || []).filter((i) => !knownItems?.has(i.id)) : null;
    if (used?.kind === 'artefact') artefactEffect(thing, where, spot);
    // #slots stays put while render() rebuilds the cards inside it; the weapon is its left half.
    if (/It's cursed!/.test(msg)) play('shadow/curse', where(gear), { anchor: [0.25, 0.8], actor: standIn(40, 40) });
    if (/^The curse lifts/.test(msg)) play('holy/feather-burst', where(gear), { anchor: [0.25, 0.5], px: 1.5 });
    if (thing === 'gold' && /^Your .* is now a /.test(msg)) {
        play('holy/feather-burst', where(gear), { anchor: [0.25, 0.5], px: 1.5, glow: '#ffd166', palette: ['#5c4a12', '#8a6e1c', '#c49a2a', '#e8c24a', '#ffe27a', '#fff6cc'] });
    }
    if (thing === 'medkit') {
        play('holy/heal', where(life), { anchor: [0.5, 0.9], actor: standIn(60, 24) });
    }
    // Spending slopcoin: a "picked up" burst on the row you bought, in slopcoin gold.
    if (/^Bought/.test(msg) && spot) play('pickups/collect-burst', spot, { px: 1.5, palette: ramp('#e8b931') });
    // A chest's contents, a purchase: the effect above says it, effects() mustn't announce them again.
    setQuietLoot(/^Bought| held: |back in your bag/.test(msg));
    render(data);
    if (opened) openChest(used, opened, last ? spot : null, spot);
    setQuietLoot(false);
    // After the redraw: the chip that was just filled flashes in the power-up's colour.
    if (/slotted into/.test(msg) && used) {
        const chip = [...document.querySelectorAll('#slots .chip:not(.empty)')].filter((c) => c.textContent === used.name).pop();
        if (chip) {
            chip.classList.add('slotted');
            burst(chip, used.color || '#ffe066');
        }
    }
    // An Upgrade Kit: the new empty slot flashes.
    if (thing === 'upgrade' && /power-up slots\.$/.test(msg)) {
        const slot = [...document.querySelectorAll('#slots .chip.empty')].pop();
        if (slot) {
            slot.classList.add('slotted');
            burst(slot, '#c66cff');
        }
    }
}

export async function logout() {
    await fetch('/api/logout', { method: 'POST' });
    setKnownItems(null);
    poll();
}

let again = false;

/** refresh fetches now, or once more after the fetch in flight. */
export async function refresh() {
    if (busy) {
        again = true;
        return;
    }
    await poll();
    if (again) {
        again = false;
        refresh();
    }
}

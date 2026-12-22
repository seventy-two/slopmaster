/** Hover tips, jargon terms (with a way into Help) and pinned item cards. */
import { turnGun } from './gunart.js';
import { $, el, syncLoops } from './util.js';
import { draw } from './app.js';

/**
 * tip gives an element a tooltip: shown at once on hover or keyboard focus,
 * and for a few seconds on a tap (phones have no hover). One floating box
 * over the page, so the cards' clipped corners can't cut it off.
 */
export function tip(e, text) {
    e.dataset.tip = text;
    e.tabIndex = 0;
    return e;
}

const tipBox = el('div', 'tip');
tipBox.setAttribute('role', 'tooltip');
tipBox.hidden = true;
document.body.append(tipBox);
let tipTimer = 0;

/** Elements whose tip is a drawn card (a player's weapon), not text. */
const tipCards = new WeakMap();

/** tipCard gives an element a hover card drawn by `draw` when it shows. */
export function tipCard(e, draw) {
    tipCards.set(e, draw);
    return tip(e, '');
}

let tipFor = null; // what the tip box is showing now
let tipDrawn = ''; // the drawn card in it, as it was made
function showTip(e) {
    if (pinned?.li === e) return; // its card is already open
    if (tipFor === e && !tipBox.hidden) return; // already up: don't redraw it somewhere else
    const draw = tipCards.get(e), card = draw?.();
    // The list was redrawn under the mouse: the same card stays as it is.
    const redrawn = !tipBox.hidden && tipFor && !tipFor.isConnected;
    tipFor = e;
    if (redrawn && card && card.outerHTML === tipDrawn) return;
    tipDrawn = card?.outerHTML || '';
    tipBox.classList.toggle('card-tip', !!draw);
    if (draw) {
        tipBox.replaceChildren(card);
        queueMicrotask(() => { turnGun(tipBox); syncLoops(); }); // once it's placed
    }
    else tipBox.textContent = e.dataset.tip;
    tipBox.hidden = false;
    tipBox.style.bottom = '';
    const r = e.getBoundingClientRect(), t = tipBox.getBoundingClientRect();
    // Cards from the Players bar open beside it, not over the list.
    const bar = draw && innerWidth > 960 && e.closest('.players');
    if (bar) {
        tipBox.style.left = `${bar.getBoundingClientRect().right + 8}px`;
        tipBox.style.top = `${Math.min(innerHeight - t.height - 8, Math.max(8, r.top + r.height / 2 - t.height / 2))}px`;
        return;
    }
    const x = Math.min(innerWidth - t.width - 8, Math.max(8, r.left + r.width / 2 - t.width / 2));
    const above = r.top - t.height - 6;
    tipBox.style.left = `${x}px`;
    // Above it, the box hangs from its bottom edge, so a picture loading late
    // grows it upwards instead of pushing it down over what you're pointing at.
    if (above >= 8) {
        tipBox.style.top = 'auto';
        tipBox.style.bottom = `${innerHeight - r.top + 6}px`;
    } else if (r.bottom + 6 + t.height <= innerHeight - 8) {
        tipBox.style.top = `${r.bottom + 6}px`;
    } else {
        // Too tall for above or below (a big weapon card in a short window):
        // kept whole inside the window, beside what you're pointing at if
        // there's room there.
        tipBox.style.top = `${Math.max(8, Math.min(r.top, innerHeight - t.height - 8))}px`;
        const right = r.right + 8, left = r.left - t.width - 8;
        if (right + t.width <= innerWidth - 8) tipBox.style.left = `${right}px`;
        else if (left >= 8) tipBox.style.left = `${left}px`;
    }
}

function hideTip() {
    clearTimeout(tipTimer);
    tipBox.hidden = true;
    tipFor = null;
}

const tipOf = (ev) => ev.target.closest?.('[data-tip]');
document.addEventListener('pointerover', (ev) => { if (ev.pointerType !== 'touch' && tipOf(ev)) showTip(tipOf(ev)); });
// Moving between the parts of one thing (its picture, its name) isn't leaving it.
document.addEventListener('pointerout', (ev) => {
    const t = tipOf(ev);
    if (ev.pointerType !== 'touch' && t && !t.contains(ev.relatedTarget)) hideTip();
});
document.addEventListener('focusin', (ev) => { if (tipOf(ev)) showTip(tipOf(ev)); });
document.addEventListener('focusout', (ev) => { if (tipOf(ev)) hideTip(); });
document.addEventListener('pointerdown', (ev) => {
    if (ev.pointerType !== 'touch') return;
    const t = tipOf(ev);
    if (!t) return hideTip();
    showTip(t);
    clearTimeout(tipTimer); // a tap also focuses the chip; the timer still hides it
    tipTimer = setTimeout(hideTip, 3000);
});
addEventListener('scroll', hideTip, { passive: true });

/**
 * The game's jargon, explained where it shows (U21): a dotted underline, a
 * one-line tip, and a click (a second tap on a phone) opens its Help section.
 */
export const TERMS = {
    dpc: ['Damage per character. Each character you type does this much damage, before crits, weaknesses and artefacts.', 'weapons'],
    avg: ["Average damage per character with this weapon's own crits, echoes and poison counted (not Vorpal, artefacts or weaknesses). The fair way to compare two guns.", 'weapons'],
    tier: ['The boss this weapon came from: each tier hits a little harder than the one before.', 'weapons'],
    wall: ['Bosses up to the wall are quick; past it each is tougher than the last. Every raid kill moves it on.', 'bosses'],
    free: ['Adrenaline not held by a running artefact: what you can spend on another one now. An artefact holds its cost while it runs and gives it back when it ends.', 'weapons'],
    mutator: ["This raid boss's rule for the whole fight.", 'bosses'],
    award: ['A raid award: an extra drop for whoever earned it in that fight.', 'drops'],
};
const AWARDS = {
    'First Blood': 'the first hit on the boss',
    Chatterbox: 'the most messages that hit it',
    'Head Shot': 'the biggest single message on it',
    Medic: 'the most knocked-out friends revived',
    'Punching Bag': 'the most of its attacks taken',
    'Last Man Standing': 'everyone still standing when a Last Man Standing boss died',
};

/** term marks e as a piece of jargon: its tip (or `text`) and a way into Help. */
export function term(e, key, text) {
    const [what, help] = TERMS[key];
    e.classList.add('term');
    e.dataset.help = help;
    tip(e, text || what);
    e.tabIndex = -1;
    return e;
}

/** award is a raid award's name, explained on hover. */
export function award(name) {
    return term(el('span', 'award', name), 'award', `${name}: ${AWARDS[name] || 'a raid award'}. An extra drop.`);
}

// A term's click opens its Help section; on a touch screen the first tap shows the tip.
let termTipUp = null;
document.addEventListener('pointerdown', (ev) => {
    const t = ev.target.closest?.('[data-help]');
    termTipUp = t && tipFor === t && !tipBox.hidden ? t : null;
}, true);
document.addEventListener('click', (ev) => {
    const t = ev.target.closest?.('[data-help]');
    if (!t) return;
    if (matchMedia('(pointer: coarse)').matches && termTipUp !== t) return;
    ev.preventDefault();
    ev.stopPropagation();
    hideTip();
    location.hash = `#help-${t.dataset.help}`;
});

/**
 * The card a folded bag item pins open when clicked: the full tile with its
 * Use/Sell buttons, until a click elsewhere, Escape or the bag redrawing.
 */
export let pinned = null;

export function pinCard(li, draw) {
    closePin();
    hideTip();
    const box = el('div', 'pin-card');
    box.append(draw());
    document.body.append(box);
    const r = li.getBoundingClientRect(), t = box.getBoundingClientRect();
    // Placed on the page (it scrolls with it), so a phone can scroll down to
    // its buttons without it closing.
    const x = Math.min(innerWidth - t.width - 8, Math.max(8, r.left));
    const below = r.bottom + 6;
    const top = below + t.height <= innerHeight - 8 || r.top - t.height - 6 < 8 ? below : r.top - t.height - 6;
    box.style.left = `${x + scrollX}px`;
    box.style.top = `${top + scrollY}px`;
    pinned = { box, li };
    turnGun(box);
    li.setAttribute('aria-expanded', 'true');
}

export function closePin() {
    if (!pinned) return;
    pinned.li.setAttribute('aria-expanded', 'false');
    pinned.box.remove();
    pinned = null;
}

// A click elsewhere closes it: a click, not a pointerdown, so a finger
// scrolling the page doesn't.
document.addEventListener('click', (ev) => {
    if (pinned && ev.target.isConnected && !pinned.box.contains(ev.target) && !pinned.li.contains(ev.target)) closePin();
});
document.addEventListener('keydown', (ev) => { if (ev.key === 'Escape') closePin(); });
// A shop card pinned from the side column (wide screens: it stays put while
// the page scrolls) would be left behind by a scroll, so it closes.
const wideSide = matchMedia('(min-width: 1260px)');
const sideScroll = () => { if (pinned && wideSide.matches && pinned.li.closest('.side')) closePin(); };
addEventListener('scroll', sideScroll, { passive: true });
$('#shop-list')?.addEventListener('scroll', sideScroll, { passive: true });

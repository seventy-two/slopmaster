/**
 * The placeholder boss: one plain grey pixel silhouette for every boss until
 * there are real designs. Drawn as an SVG of 24 x 24 pixel squares.
 * '#' is the body, '+' its shade, 'o' the eyes.
 */
const ART = [
    '........................',
    '........................',
    '.....#............#.....',
    '.....##..........##.....',
    '......##.######.##......',
    '.......##########.......',
    '......############......',
    '......###oo##oo###......',
    '......###oo##oo###......',
    '......############......',
    '.......##########.......',
    '...##.####++++####.##...',
    '..###############+####..',
    '..##.############+#.##..',
    '..##.############+#.##..',
    '..#..####++++####+#..#..',
    '.....############+#.....',
    '.....#####++++####......',
    '......####....####......',
    '......###......###......',
    '......###......###......',
    '.....####......####.....',
    '....+++++......+++++....',
    '........................',
];

const CLASS = { '#': 'body', '+': 'shade', o: 'eye' };

let cached = null;

/** bossSVG is the sprite as SVG markup (the same for every boss for now). */
export function bossSVG() {
    if (cached) return cached;
    const rects = [];
    ART.forEach((row, y) => {
        [...row].forEach((ch, x) => {
            if (CLASS[ch]) rects.push(`<rect class="${CLASS[ch]}" x="${x}" y="${y}" width="1" height="1"/>`);
        });
    });
    cached = `<svg viewBox="0 0 24 24" aria-hidden="true">${rects.join('')}</svg>`;
    return cached;
}

import type { CSSProperties } from "react";

/** The sixteen colours a terminal has of its own, Solarized as the page's other parts are. */
const NAMED = [
	["#073642", "#dc322f", "#859900", "#b58900", "#268bd2", "#d33682", "#2aa198", "#eee8d5"],
	["#586e75", "#cb4b16", "#93a1a1", "#839496", "#657b83", "#6c71c4", "#93a1a1", "#fdf6e3"],
].flat();

const CUBE = [0, 95, 135, 175, 215, 255];

const indexed = (n: number): string => {
	if (n < 16) return NAMED[n]!;
	if (n >= 232) return `rgb(${[0, 0, 0].map(() => 8 + (n - 232) * 10).join(" ")})`;
	const at = n - 16;
	return `rgb(${CUBE[Math.floor(at / 36)]} ${CUBE[Math.floor(at / 6) % 6]} ${CUBE[at % 6]})`;
};

type Look = {
	color?: string;
	background?: string;
	bold?: boolean;
	faint?: boolean;
	italic?: boolean;
	underline?: boolean;
	strike?: boolean;
	reverse?: boolean;
};

const looks = new Map<string, CSSProperties>();

/** The CSS of a style's SGR parameters, such as `1;38;2;133;153;0`. */
export function cssOf(style: string): CSSProperties {
	const known = looks.get(style);
	if (known !== undefined) return known;
	const css = toCss(read(style));
	looks.set(style, css);
	return css;
}

function read(style: string): Look {
	const look: Look = {};
	const codes = style.split(/[;:]/).map(Number);
	for (let i = 0; i < codes.length; i++) {
		const code = codes[i]!;
		if (code === 38 || code === 48) {
			const rgb = codes[i + 1] === 2;
			const colour = rgb ? `rgb(${codes[i + 2]} ${codes[i + 3]} ${codes[i + 4]})` : indexed(codes[i + 2] ?? 0);
			look[code === 38 ? "color" : "background"] = colour;
			i += rgb ? 4 : 2;
		} else if (code === 1) look.bold = true;
		else if (code === 2) look.faint = true;
		else if (code === 3) look.italic = true;
		else if (code === 4) look.underline = true;
		else if (code === 7) look.reverse = true;
		else if (code === 9) look.strike = true;
		else if (code === 22) look.bold = look.faint = false;
		else if (code === 23) look.italic = false;
		else if (code === 24) look.underline = false;
		else if (code === 27) look.reverse = false;
		else if (code === 29) look.strike = false;
		else if (code === 39) delete look.color;
		else if (code === 49) delete look.background;
		else if (code >= 30 && code <= 37) look.color = NAMED[code - 30]!;
		else if (code >= 40 && code <= 47) look.background = NAMED[code - 40]!;
		else if (code >= 90 && code <= 97) look.color = NAMED[code - 82]!;
		else if (code >= 100 && code <= 107) look.background = NAMED[code - 92]!;
	}
	return look;
}

function toCss(look: Look): CSSProperties {
	const { color = "var(--trail-text)", background = "var(--trail-page)" } = look;
	const [front, back] = look.reverse ? [background, color] : [look.color, look.background];
	const lines = [look.underline && "underline", look.strike && "line-through"].filter(Boolean).join(" ");
	return {
		...(front === undefined ? {} : { color: front }),
		...(back === undefined ? {} : { background: back }),
		...(look.bold ? { fontWeight: 700 } : {}),
		...(look.faint ? { opacity: 0.6 } : {}),
		...(look.italic ? { fontStyle: "italic" } : {}),
		...(lines === "" ? {} : { textDecoration: lines }),
	};
}

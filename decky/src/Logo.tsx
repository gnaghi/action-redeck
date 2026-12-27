// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// The logo, from packaging/logo/logo.svg. It is drawn here so that the plugin
// has no picture to load.

const LETTERS = [
  "M178 150 L226 150 L168 345 L120 345 Z",
  "M178 150 L226 150 L368.8 630 L320.8 630 Z",
  "M158 268 L240 268 L240 300 L158 300 Z",
  "M430 150 H385 A97.5 97.5 0 0 0 385 345 H430 V301 H385 A53.5 53.5 0 0 1 385 194 H430 Z",
  "M446 150 L582 150 L582 194 L446 194 Z",
  "M492 150 L536 150 L536 345 L492 345 Z",
  "M606 150 L650 150 L650 345 L606 345 Z",
  "M606 134 L606 92 L650 134 Z",
  "M886 150 L930 150 L930 345 L886 345 Z",
  "M886 150 L936 150 L1042 345 L992 345 Z",
  "M998 100 L1042 100 L1042 345 L998 345 Z",
  "M120 405 H195 A60 60 0 0 1 212 522 L246 600 H196 L166 528 V490 H190 A22 22 0 0 0 190 446 H164 V600 H120 Z",
  "M319.8 405 L442 405 L442 449 L332.9 449 Z",
  "M342.5 481 L424 481 L424 525 L355.5 525 Z",
  "M364.8 556 L442 556 L442 600 L377.8 600 Z",
  "M470 405 H525 A97.5 97.5 0 0 1 525 600 H470 Z M514 449 V556 H525 A53.5 53.5 0 0 0 525 449 Z",
  "M650 405 L694 405 L694 600 L650 600 Z",
  "M650 405 L762 405 L762 449 L650 449 Z",
  "M650 481 L746 481 L746 525 L650 525 Z",
  "M650 556 L762 556 L762 600 L650 600 Z",
  "M896 405 H880 A97.5 97.5 0 0 0 880 600 H896 V556 H880 A53.5 53.5 0 0 1 880 449 H896 Z",
  "M920 405 L964 405 L964 600 L920 600 Z",
  "M1010 405 L1064 405 L1004 510 L950 510 Z",
  "M966 482 L1018 482 L1092 650 L1040 650 Z",
].join(" ");

const RAINBOW: [number, string][] = [
  [0, "#0b6b3a"],
  [0.13, "#1f8f3a"],
  [0.24, "#c9c81e"],
  [0.36, "#f0b429"],
  [0.47, "#ee6a3c"],
  [0.58, "#d81e4e"],
  [0.74, "#b0128a"],
  [0.88, "#5a1a9a"],
  [1, "#2c1a7a"],
];

const STEEL: [number, string][] = [
  [0, "#8d9096"],
  [0.22, "#e4e6e9"],
  [0.47, "#74777d"],
  [0.53, "#5d6066"],
  [0.78, "#dcdee2"],
  [1, "#85888e"],
];

const stops = (colors: [number, string][]) =>
  colors.map(([offset, color]) => <stop key={offset} offset={offset} stopColor={color} />);

export function Logo() {
  return (
    <svg
      viewBox="0 0 1200 720"
      role="img"
      aria-label="Action ReDeck"
      style={{ display: "block", width: "100%", borderRadius: "4px" }}
    >
      <defs>
        <linearGradient
          id="redeck-rainbow"
          gradientUnits="userSpaceOnUse"
          x1="120"
          y1="0"
          x2="1075"
          y2="90"
        >
          {stops(RAINBOW)}
        </linearGradient>
        <linearGradient id="redeck-steel" x1="0" y1="0" x2="0" y2="1">
          {stops(STEEL)}
        </linearGradient>
        <path id="redeck-letters" d={LETTERS} />
        <g id="redeck-sight" fill="none">
          <circle cx="772" cy="247" r="74" strokeWidth="22" />
          <path d="M674 247 H870 M772 143 V351" strokeWidth="13" />
        </g>
      </defs>
      <rect width="1200" height="720" fill="#12307c" />
      <rect x="36" y="36" width="1128" height="648" fill="url(#redeck-steel)" />
      <g fill="none" stroke="#fff" strokeOpacity="0.38" strokeWidth="7">
        <circle cx="330" cy="375" r="250" />
        <path d="M36 375 H1164 M330 36 V684" />
      </g>
      <path d="M84 71 H514" stroke="#f0a63a" strokeWidth="22" strokeDasharray="16 30" />
      <rect x="120" y="660" width="800" height="11" fill="url(#redeck-rainbow)" />
      <g fill="#14121c">
        {[9, 8, 7, 6, 5, 4, 3, 2, 1].map((i) => (
          <use key={i} href="#redeck-letters" x={i} y={i} />
        ))}
      </g>
      <use href="#redeck-letters" x="-2.5" y="-2.5" fill="#fff" fillOpacity="0.75" />
      <use href="#redeck-letters" fill="url(#redeck-rainbow)" />
      <use href="#redeck-sight" x="-2.5" y="-2.5" stroke="#fff" strokeOpacity="0.6" />
      <use href="#redeck-sight" stroke="#17151f" />
    </svg>
  );
}

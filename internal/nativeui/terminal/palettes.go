// Code generated from web/assets/terminal-appearance.js by hand-run script; keep in step with it.

package terminal

// Palette is a terminal colour scheme (terminal-appearance.js palette()).
type Palette struct {
	Background, Foreground, Cursor, Selection string
	ANSI                                      [16]string
}

// Preset is one entry of the colour scheme list, in the page's order.
type Preset struct {
	Key, Name string
	Colors    Palette
}

// DarkPalette and LightPalette are the app scheme for the dark and light themes.
var DarkPalette = Palette{Background: "#0b1220", Foreground: "#dce6f6", Cursor: "#7eb0ff", Selection: "#537bac66", ANSI: [16]string{"#243149", "#f37d88", "#6aca9e", "#eec16f", "#7baaff", "#c996e9", "#67cdd1", "#c8d4e8", "#73829a", "#ffa1a9", "#8ce2b6", "#ffda91", "#9fc1ff", "#deb4f6", "#8ce4e7", "#f1f6ff"}}

var LightPalette = Palette{Background: "#f9fbfe", Foreground: "#20324c", Cursor: "#2465bc", Selection: "#93bfff77", ANSI: [16]string{"#23344b", "#b3273b", "#17734a", "#916400", "#2465bc", "#7b4099", "#07847e", "#74849b", "#6c7f96", "#cc354b", "#208d5e", "#a87400", "#3477ce", "#9654b5", "#0c9890", "#172c47"}}

// Presets are PRESETS of terminal-appearance.js.
var Presets = []Preset{
	{"dark", "Network Toolkit Dark", Palette{Background: "#0b1220", Foreground: "#dce6f6", Cursor: "#7eb0ff", Selection: "#537bac66", ANSI: [16]string{"#243149", "#f37d88", "#6aca9e", "#eec16f", "#7baaff", "#c996e9", "#67cdd1", "#c8d4e8", "#73829a", "#ffa1a9", "#8ce2b6", "#ffda91", "#9fc1ff", "#deb4f6", "#8ce4e7", "#f1f6ff"}}},
	{"light", "Network Toolkit Light", Palette{Background: "#f9fbfe", Foreground: "#20324c", Cursor: "#2465bc", Selection: "#93bfff77", ANSI: [16]string{"#23344b", "#b3273b", "#17734a", "#916400", "#2465bc", "#7b4099", "#07847e", "#74849b", "#6c7f96", "#cc354b", "#208d5e", "#a87400", "#3477ce", "#9654b5", "#0c9890", "#172c47"}}},
	{"mobaCurrent", "MobaXterm - Imported color theme", Palette{Background: "#1e1e1e", Foreground: "#ececec", Cursor: "#b4b4c0", Selection: "#64688099", ANSI: [16]string{"#1e1e1e", "#ff6060", "#0eb16c", "#bebe12", "#1296be", "#ff4dff", "#54ccef", "#cccccc", "#808080", "#ff8080", "#18ed93", "#dedc12", "#1bbae9", "#ff7dff", "#8eddf4", "#cccccc"}}},
	{"pastelDusk", "Pastel Dusk", Palette{Background: "#292638", Foreground: "#ebe5f6", Cursor: "#e9b7d2", Selection: "#594963aa", ANSI: [16]string{"#302b42", "#ed9ca8", "#a9deb6", "#eed6a7", "#a5c5f5", "#d9b7ee", "#a4dfe7", "#e1dbea", "#716d8b", "#ffc0c7", "#c4edce", "#ffe8c4", "#c7d9ff", "#edcafa", "#c2eef3", "#f9f6ff"}}},
	{"pastelMint", "Pastel Mint", Palette{Background: "#243630", Foreground: "#e2f5e8", Cursor: "#b1eed3", Selection: "#4f807077", ANSI: [16]string{"#283d34", "#eaa7ab", "#a7dfbe", "#f0d9ac", "#a7c5de", "#cdb7ec", "#a8dedc", "#d5eee1", "#63857a", "#ffc5cc", "#c8f2d6", "#ffecc9", "#c0daef", "#e8d4fa", "#c8faf2", "#f4fff7"}}},
	{"pastelLavender", "Pastel Lavender", Palette{Background: "#352e45", Foreground: "#f1e8ff", Cursor: "#d6b8ff", Selection: "#8b73a566", ANSI: [16]string{"#39334f", "#f0a9be", "#b3e6c8", "#f9ddaa", "#b9cdff", "#dfbbff", "#ace6ee", "#e6e0f3", "#8b85a4", "#ffceda", "#cff5dc", "#fcebc6", "#d5e2ff", "#f0d7ff", "#c7f4f5", "#ffffff"}}},
	{"rosePine", "Rosé Pine", Palette{Background: "#191724", Foreground: "#e0def4", Cursor: "#c4a7e7", Selection: "#403d5266", ANSI: [16]string{"#26233a", "#eb6f92", "#9ccfd8", "#f6c177", "#31748f", "#c4a7e7", "#ebbcba", "#e0def4", "#6e6a86", "#eb6f92", "#9ccfd8", "#f6c177", "#31748f", "#c4a7e7", "#ebbcba", "#e0def4"}}},
	{"catppuccin", "Catppuccin Mocha", Palette{Background: "#1e1e2e", Foreground: "#cdd6f4", Cursor: "#f5e0dc", Selection: "#45475a99", ANSI: [16]string{"#45475a", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#f5c2e7", "#94e2d5", "#bac2de", "#585b70", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#f5c2e7", "#94e2d5", "#a6adc8"}}},
	{"nord", "Nord", Palette{Background: "#2e3440", Foreground: "#eceff4", Cursor: "#88c0d0", Selection: "#434c5e99", ANSI: [16]string{"#3b4252", "#bf616a", "#a3be8c", "#ebcb8b", "#81a1c1", "#b48ead", "#88c0d0", "#e5e9f0", "#4c566a", "#bf616a", "#a3be8c", "#ebcb8b", "#81a1c1", "#b48ead", "#8fbcbb", "#eceff4"}}},
	{"tokyoNight", "Tokyo Night", Palette{Background: "#1a1b26", Foreground: "#c0caf5", Cursor: "#7aa2f7", Selection: "#3b4261aa", ANSI: [16]string{"#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6", "#565f89", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#c0caf5"}}},
	{"gruvbox", "Gruvbox Dark", Palette{Background: "#282828", Foreground: "#ebdbb2", Cursor: "#fabd2f", Selection: "#504945aa", ANSI: [16]string{"#282828", "#cc241d", "#98971a", "#d79921", "#458588", "#b16286", "#689d6a", "#a89984", "#928374", "#fb4934", "#b8bb26", "#fabd2f", "#83a598", "#d3869b", "#8ec07c", "#ebdbb2"}}},
	{"dracula", "Dracula", Palette{Background: "#282a36", Foreground: "#f8f8f2", Cursor: "#f8f8f2", Selection: "#44475a", ANSI: [16]string{"#21222c", "#ff5555", "#50fa7b", "#f1fa8c", "#bd93f9", "#ff79c6", "#8be9fd", "#f8f8f2", "#6272a4", "#ff6e6e", "#69ff94", "#ffffa5", "#d6acff", "#ff92df", "#a4ffff", "#ffffff"}}},
	{"solarizedDark", "Solarized Dark", Palette{Background: "#002b36", Foreground: "#839496", Cursor: "#93a1a1", Selection: "#073642", ANSI: [16]string{"#073642", "#dc322f", "#859900", "#b58900", "#268bd2", "#d33682", "#2aa198", "#eee8d5", "#586e75", "#cb4b16", "#93a1a1", "#839496", "#657b83", "#6c71c4", "#93a1a1", "#fdf6e3"}}},
	{"solarizedLight", "Solarized Light", Palette{Background: "#fdf6e3", Foreground: "#657b83", Cursor: "#586e75", Selection: "#eee8d5", ANSI: [16]string{"#073642", "#dc322f", "#859900", "#b58900", "#268bd2", "#d33682", "#2aa198", "#eee8d5", "#586e75", "#cb4b16", "#93a1a1", "#839496", "#657b83", "#6c71c4", "#93a1a1", "#fdf6e3"}}},
	{"darkLight", "Dark background / Light text", Palette{Background: "#000000", Foreground: "#f2f2f2", Cursor: "#c0c0c0", Selection: "#4a5a7099", ANSI: [16]string{"#000000", "#cd3131", "#0dbc79", "#e5e510", "#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5", "#767676", "#f14c4c", "#23d18b", "#f5f543", "#3b8eea", "#d670d6", "#29b8db", "#ffffff"}}},
	{"lightDark", "Light background / Dark text", Palette{Background: "#ffffff", Foreground: "#1a1a1a", Cursor: "#1a1a1a", Selection: "#add6ff99", ANSI: [16]string{"#000000", "#c91b00", "#00a600", "#a68b00", "#0451a5", "#bc05bc", "#0598bc", "#a0a0a0", "#666666", "#e64a3c", "#2fb64f", "#b5a000", "#2f71d1", "#c14ec9", "#11a2c2", "#2b2b2b"}}},
	{"softPastel", "Soft pastel", Palette{Background: "#2a2a33", Foreground: "#e4e1ea", Cursor: "#d9c6f0", Selection: "#55557588", ANSI: [16]string{"#33333d", "#f2a7b0", "#b5e3c0", "#f3dcab", "#a9c8f2", "#d8bdf2", "#a9e2e4", "#e4e1ea", "#7a788a", "#ffc4cb", "#ccf0d5", "#fbe9c5", "#c6dcfb", "#e8d3fb", "#c6f0f1", "#ffffff"}}},
	{"bright", "Bright", Palette{Background: "#000000", Foreground: "#ffffff", Cursor: "#ffffff", Selection: "#3a6ea5aa", ANSI: [16]string{"#000000", "#ff3b3b", "#3bff5c", "#fff23b", "#3b8bff", "#ff3bf5", "#3bf5ff", "#ffffff", "#808080", "#ff6e6e", "#6eff86", "#fff76e", "#6eaaff", "#ff6ef8", "#6ef8ff", "#ffffff"}}},
	{"monokai", "Monokai", Palette{Background: "#272822", Foreground: "#f8f8f2", Cursor: "#f8f8f0", Selection: "#49483e", ANSI: [16]string{"#272822", "#f92672", "#a6e22e", "#f4bf75", "#66d9ef", "#ae81ff", "#a1efe4", "#f8f8f2", "#75715e", "#f92672", "#a6e22e", "#f4bf75", "#66d9ef", "#ae81ff", "#a1efe4", "#f9f8f5"}}},
	{"afterglow", "AfterGlow", Palette{Background: "#2c2c2c", Foreground: "#d6d6d6", Cursor: "#d9d9d9", Selection: "#5a647e", ANSI: [16]string{"#1c1c1c", "#bc5653", "#909d63", "#ebc17a", "#7eaac7", "#aa6292", "#86d3ce", "#cacaca", "#636363", "#bc5653", "#909d63", "#ebc17a", "#7eaac7", "#aa6292", "#86d3ce", "#f7f7f7"}}},
	{"monochrome", "Monochrome", Palette{Background: "#000000", Foreground: "#d0d0d0", Cursor: "#ffffff", Selection: "#5a5a5a", ANSI: [16]string{"#000000", "#bdbdbd", "#cfcfcf", "#e0e0e0", "#9e9e9e", "#b5b5b5", "#c8c8c8", "#e8e8e8", "#5f5f5f", "#d5d5d5", "#e3e3e3", "#f0f0f0", "#bfbfbf", "#cfcfcf", "#dcdcdc", "#ffffff"}}},
	{"campbell", "Windows Campbell", Palette{Background: "#0c0c0c", Foreground: "#cccccc", Cursor: "#ffffff", Selection: "#264f78", ANSI: [16]string{"#0c0c0c", "#c50f1f", "#13a10e", "#c19c00", "#0037da", "#881798", "#3a96dd", "#cccccc", "#767676", "#e74856", "#16c60c", "#f9f1a5", "#3b78ff", "#b4009e", "#61d6d6", "#f2f2f2"}}},
}

// ANSINames are the colour keys in palette order.
var ANSINames = [16]string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white", "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"}

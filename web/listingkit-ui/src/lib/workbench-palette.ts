export const workbenchPalettes = [
  { value: "blue-purple", label: "蓝灰紫" },
  { value: "graphite-blue", label: "石墨蓝" },
  { value: "forest-green", label: "深绿" },
] as const;

export type WorkbenchPalette = (typeof workbenchPalettes)[number]["value"];

export const defaultWorkbenchPalette = workbenchPalettes[0].value;
const attribute = "data-workbench-palette";
const storageKey = "listingkit-workbench-palette";
const values: readonly string[] = workbenchPalettes.map(({ value }) => value);

// Restore the appearance before paint, using only a fixed list of known palettes.
export const restoreWorkbenchPaletteScript = `try {
  const palette = localStorage.getItem(${JSON.stringify(storageKey)});
  if (${JSON.stringify(values)}.includes(palette)) {
    document.documentElement.setAttribute(${JSON.stringify(attribute)}, palette);
  }
} catch {}`;

export function readWorkbenchPalette(): WorkbenchPalette {
  const palette = document.documentElement.getAttribute(attribute);
  return workbenchPalettes.find(({ value }) => value === palette)?.value ?? defaultWorkbenchPalette;
}

export function applyWorkbenchPalette(palette: WorkbenchPalette) {
  document.documentElement.setAttribute(attribute, palette);
  try {
    localStorage.setItem(storageKey, palette);
  } catch {
    // The selection still applies in this document if storage is unavailable.
  }
}

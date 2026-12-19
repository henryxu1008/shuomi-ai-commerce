// Offline-only, deterministic layout fixtures; no model or network input.
export const BASIC = "https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json";
export const LOCAL = "https://shuomi.example.invalid/catalogs/1863/v1/catalog.json";

export function surfaceFor(scene) {
  const slots = scene === "review" ? ["note", "comparison", "review"]
    : scene === "clarification" ? ["note", "choice"] : null;
  if (!slots) throw new Error("Unknown offline scene");
  return { version: "1.0", createSurface: {
    surfaceId: "offline-" + scene, catalogId: BASIC, sendDataModel: false,
    components: [
      { id: "root", component: "Column", children: slots },
      ...slots.map(slot => ({ id: slot, component: "LocalSlot", "@catalogId": LOCAL, slot })),
    ],
  }};
}

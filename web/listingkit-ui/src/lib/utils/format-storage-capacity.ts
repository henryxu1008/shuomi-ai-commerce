export function formatStorageCapacity(bytes: string): string {
  const amount = BigInt(bytes);
  const hundredths = amount * BigInt(100) / BigInt(1073741824);
  if (amount > BigInt(0) && hundredths === BigInt(0)) return "< 0.01 GiB";
  const fraction = (hundredths % BigInt(100)).toString().padStart(2, "0");
  return `${hundredths / BigInt(100)}.${fraction} GiB`;
}

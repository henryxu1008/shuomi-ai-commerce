export class SupplyAPIError extends Error {
  constructor(public readonly code:string,public readonly status:number){super(code)}
}

export function supplyAccessChanged(error: unknown) {
  return error instanceof SupplyAPIError && (
    error.status === 401 || error.status === 403 ||
    error.code === "PERMISSION_DENIED" || error.code === "AUTHENTICATION_REQUIRED" ||
    error.code === "IDENTITY_CONTEXT_CHANGED" || error.code === "ORGANIZATION_CONTEXT_CHANGED"
  );
}

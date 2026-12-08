export type ServiceErrorCode = "bad_request" | "unauthorized" | "forbidden" | "not_found" | "conflict";

const STATUS: Record<ServiceErrorCode, 400 | 401 | 403 | 404 | 409> = {
  bad_request: 400,
  unauthorized: 401,
  forbidden: 403,
  not_found: 404,
  conflict: 409,
};

/**
 * An expected failure from the services layer. The API maps it to an HTTP
 * status; pages can check `code` (for example, call notFound() on not_found).
 */
export class ServiceError extends Error {
  readonly code: ServiceErrorCode;
  constructor(code: ServiceErrorCode, message: string) {
    super(message);
    this.name = "ServiceError";
    this.code = code;
  }
  get status() {
    return STATUS[this.code];
  }
}

export const notFound = (what: string) => new ServiceError("not_found", `${what} not found`);
export const forbidden = (message: string) => new ServiceError("forbidden", message);
export const badRequest = (message: string) => new ServiceError("bad_request", message);
export const conflict = (message: string) => new ServiceError("conflict", message);

export function isServiceError(err: unknown): err is ServiceError {
  return err instanceof ServiceError;
}

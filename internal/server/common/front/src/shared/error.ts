import { APIError } from './api';

export function publicError(error: unknown, t: (key: string, args?: Record<string, string>) => string) {
  let message = t("The request failed. Please try again.");
  if (error instanceof APIError) {
    if (error.status === 207) message = t("Some changes could not be completed. Check the connections and retry the remaining changes.");
    if (error.status === 403) message = t("You do not have permission for this action.");
    if (error.status === 404) message = t("Record not found.");
    if (error.status === 409) message = t("The data changed or this record already exists. Refresh the page.");
    if (error.status === 429) message = t("Too many attempts. Please try again later.");
    if (error.errorID) message += ` ${t("Error ID: {id}", { id: error.errorID })}`;
  }
  return message;
}

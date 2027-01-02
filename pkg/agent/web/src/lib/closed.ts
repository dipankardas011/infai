// Per tab and across reloads, so a reload never loads what this tab closed.
const closedKey = (id: string) => `closed:${id}`;
export const isMarkedClosed = (id: string) => !!sessionStorage.getItem(closedKey(id));
export const markClosed = (id: string) => sessionStorage.setItem(closedKey(id), "1");
export const unmarkClosed = (id: string) => sessionStorage.removeItem(closedKey(id));

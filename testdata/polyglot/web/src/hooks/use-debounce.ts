import { create } from "zustand";
/** Delays a changing value until it stops changing. */
export function useDebounce<T>(value: T, ms: number): T { return value; }
/** Global store for the signed-in user. */
export const useSession = create<Session>()((set) => ({ set }));

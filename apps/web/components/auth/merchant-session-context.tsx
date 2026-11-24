"use client"

import { createContext, useContext } from "react"

// Supplied only by the existing boundary after checking the current identity
// and workspace. A recovery locator is never used as an authorization source.
export const MerchantSessionScope = createContext("")
export function useMerchantSessionScope() { return useContext(MerchantSessionScope) }

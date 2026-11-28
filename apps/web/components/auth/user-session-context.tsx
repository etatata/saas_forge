"use client"

import { createContext, useContext } from "react"

export const UserSessionScope = createContext("")
export function useUserSessionScope() { return useContext(UserSessionScope) }

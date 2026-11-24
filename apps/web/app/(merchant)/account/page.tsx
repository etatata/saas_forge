import type {Metadata} from "next"
import {PersonalAccount} from "@/components/account/personal-account"
export const metadata:Metadata={title:"个人账号 · 店映 AI"}
export default function Page(){return <PersonalAccount/>}

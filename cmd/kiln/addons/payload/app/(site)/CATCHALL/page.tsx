import config from "@payload-config"
import {getPayload} from "payload"
import {notFound} from "next/navigation"
export const dynamic="force-dynamic"
export default async function Page({params}:{params:Promise<{slug:string[]}>}){
 const {slug}=await params
 if(["admin","api","cms-api","_next"].includes(slug[0]))notFound()
 const cms=await getPayload({config})
 const {docs}=await cms.find({collection:"pages",where:{path:{equals:"/"+slug.join("/")}},draft:false,overrideAccess:false,limit:1})
 if(!docs.length)notFound()
 return <main className="wrap narrow"><h1>{docs[0].title}</h1><p style={{whiteSpace:"pre-line"}}>{docs[0].body}</p></main>
}

package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

func generate(kind, name string, fields []string, preview bool) {
	if kind == "page" || kind == "migration" {
		generateFile(kind, name, preview)
		return
	}
	validateName(name)
	slug := strings.ToLower(name)
	mod := strings.Fields(string(read("go.mod")))[1]
	if kind == "service" || kind == "controller" {
		path := "app/services/" + slug + "_service.go"
		body := "package services\ntype " + name + " struct{}"
		if kind == "controller" {
			path = "app/controllers/" + slug + "_controller.go"
			body = fmt.Sprintf(`package controllers
import "github.com/tyharg/kiln"
type %[1]sController struct{}
func(c *%[1]sController) Index(ctx *kiln.Context, _ kiln.Empty) (string,error) {
    return "%[1]s",nil
}`, name)
		}
		if emitFile(path, body, preview) {
			syncApp()
		}

		return
	}
	if kind != "resource" || len(fields) == 0 {
		panic("generate resource Product name:string price:decimal")
	}
	var schema, dto, assign, selects, ui, patch, update string
	seen := map[string]bool{}
	for _, spec := range fields {
		k, t, _ := strings.Cut(spec, ":")
		if !regexp.MustCompile(`^[a-z][a-z0-9]*$`).MatchString(k) || k == "id" {
			panic("invalid field " + k)
		}
		if seen[k] {
			panic("duplicate field " + k)
		}
		seen[k] = true
		key := strings.ToUpper(k[:1]) + k[1:]
		entType := map[string]string{"decimal": "Float", "string": "String", "integer": "Int", "bool": "Bool"}[t]
		typ := map[string]string{"decimal": "float64", "string": "string", "integer": "int", "bool": "bool"}[t]
		if typ == "" {
			panic("unsupported type " + t)
		}
		schema += fmt.Sprintf("field.%s(%q),", entType, k)
		dto += fmt.Sprintf("%s %s \x60json:\"%s\"\x60\n", key, typ, k)
		patch += fmt.Sprintf("%s kiln.Field[%s] \x60json:\"%s\"\x60\n", key, typ, k)
		update += fmt.Sprintf("if v,ok:=in.%s.Get();ok{q.Set%s(v); changed=true};", key, key)
		assign += ".Set" + key + "(in." + key + ")"
		selects += key + ":p." + key + ","
		ui += fmt.Sprintf("{name:%q,type:%q},", k, t)
	}
	rep := strings.NewReplacer("MODEL", name, "SLUG", slug, "MODULE", mod, "FIELDS", schema, "DTO", dto, "ASSIGN", assign, "SELECTS", selects, "FORM", ui, "PATCHDTO", patch, "APPLYPATCH", update)
	templates := map[string]string{
		"ent/schema/SLUG.go": `package schema
 import("entgo.io/ent";"entgo.io/ent/schema/field")
 type MODEL struct{ent.Schema}
 func(MODEL) Fields()[]ent.Field{return []ent.Field{FIELDS}}
 `,
		"app/services/SLUGs_service.go": `package services
 import("context";"MODULE/ent";"github.com/tyharg/kiln")
 type MODELs struct{DB *ent.Client}
 type MODELInput struct{DTO}
 type MODELPatch struct{PATCHDTO}
 type MODELView struct{ID int;DTO}
 func viewMODEL(p *ent.MODEL,e error)(MODELView,error){
 if ent.IsNotFound(e){return MODELView{},kiln.Fail(404,"MODEL not found")}
 if e!=nil{return MODELView{},e};return MODELView{ID:p.ID,SELECTS},nil}
 func(s *MODELs)List(ctx context.Context)([]MODELView,error){
 rows,e:=s.DB.MODEL.Query().Limit(100).All(ctx);out:=[]MODELView{}
 for _,p:=range rows{v,_:=viewMODEL(p,nil);out=append(out,v)};return out,e}
 func(s *MODELs)Get(ctx context.Context,id int)(MODELView,error){return viewMODEL(s.DB.MODEL.Get(ctx,id))}
 func(s *MODELs)Create(ctx context.Context,in MODELInput)(MODELView,error){return viewMODEL(s.DB.MODEL.Create()ASSIGN.Save(ctx))}
 func(s *MODELs)Update(ctx context.Context,id int,in MODELPatch)(MODELView,error){q:=s.DB.MODEL.UpdateOneID(id);changed:=false;APPLYPATCH if !changed{return MODELView{},kiln.Fail(422,"Supply at least one field")};return viewMODEL(q.Save(ctx))}
 func(s *MODELs)Delete(ctx context.Context,id int)error{err:=s.DB.MODEL.DeleteOneID(id).Exec(ctx);if ent.IsNotFound(err){return kiln.Fail(404,"MODEL not found")};return err}
 `,
		"app/controllers/SLUGs_controller.go": `package controllers
 import("MODULE/app/services";"github.com/tyharg/kiln")
 type MODELsController struct{Items *services.MODELs}
 func(c *MODELsController)Index(ctx *kiln.Context,_ kiln.Empty)([]services.MODELView,error){return c.Items.List(ctx)}
 func(c *MODELsController)Show(ctx *kiln.Context,_ kiln.Empty)(services.MODELView,error){id,e:=ctx.PositiveID("id");if e!=nil{return services.MODELView{},e};return c.Items.Get(ctx,id)}
 // Policy: admin
 func(c *MODELsController)Create(ctx *kiln.Context,in services.MODELInput)(services.MODELView,error){return c.Items.Create(ctx,in)}
 // Policy: admin
 func(c *MODELsController)Update(ctx *kiln.Context,in services.MODELPatch)(services.MODELView,error){id,e:=ctx.PositiveID("id");if e!=nil{return services.MODELView{},e};return c.Items.Update(ctx,id,in)}
 // Policy: admin
 func(c *MODELsController)Delete(ctx *kiln.Context,_ kiln.Empty)(kiln.Empty,error){id,e:=ctx.PositiveID("id");if e!=nil{return kiln.Empty{},e};return kiln.Empty{},c.Items.Delete(ctx,id)}
 `,
		"web/app/SLUGs/page.tsx": `import {publicApi} from "@/generated/server"
 import Editor from "./editor"
 export default async function Page(){return <main><h1>MODELs</h1><Editor rows={await publicApi.SLUGsIndex()}/></main>}`,
		"web/app/SLUGs/editor.tsx": `"use client"
 import {api} from "@/generated/api"
 import {useState} from "react"
 const fields=[FORM]
 type Row=Awaited<ReturnType<typeof api.SLUGsIndex>>[number]
 export default function Editor({rows}:{rows:Row[]}){
 const [item,set]=useState<Row>()
 async function save(data:FormData){
 const val=Object.fromEntries(fields.map(({name,type})=>[name,type==="string"?String(data.get(name)):type==="bool"?data.has(name):Number(data.get(name))])) as Parameters<typeof api.SLUGsCreate>[0]
 try{if(item){
 const delta=Object.fromEntries(Object.entries(val).filter(([key,v])=>item[key as keyof Row]!==v))
 if(!Object.keys(delta).length)return
 await api.SLUGsUpdate(item.ID,delta)
 }else await api.SLUGsCreate(val);location.reload()}catch(e){alert(String(e))}}
 return <><form onSubmit={e=>{e.preventDefault();void save(new FormData(e.currentTarget))}} key={item?.ID}>{fields.map(f=><label key={f.name}>{f.name} <input name={f.name} type={f.type==="bool"?"checkbox":f.type==="string"?"text":"number"} step="any" defaultChecked={Boolean(item?.[f.name as keyof Row])} defaultValue={String(item?.[f.name as keyof Row]??"")}/></label>)}<button>Save</button></form>
 {rows.map(r=><p key={r.ID}>{JSON.stringify(r)} <button onClick={()=>set(r)}>Edit</button><button onClick={()=>api.SLUGsDelete(r.ID).then(()=>location.reload()).catch(e=>alert(String(e)))}>Delete</button></p>)}</>}
 `,
		"app/services/SLUG_test.go": `package services
 import("testing";"MODULE/ent")
 func TestMODELView(t *testing.T){v,e:=viewMODEL(&ent.MODEL{ID:42},nil);if e!=nil||v.ID!=42{t.Fatal(v,e)}}`,
	}
	checkPage(slug + "s")
	for file := range templates {
		if path := rep.Replace(file); exists(path) {
			panic("already exists: " + path)
		}
	}
	for _, file := range keys(templates) {
		emitFile(rep.Replace(file), rep.Replace(templates[file]), preview)
	}
	if preview {
		return
	}
	generateEnt()
	syncApp()
	tidyModule()
	fmt.Fprintln(os.Stdout, "Generated /"+slug+"s. Writes require the admin policy.")
}

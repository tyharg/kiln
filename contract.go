package kiln

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type route struct {
	Method, Path, Op, Policy string
	Status                   int
	Input, Output            reflect.Type
}
type object = map[string]any

func shape(t reflect.Type) (string, object) {
	switch t.Kind() {
	case reflect.Pointer:
		s, j := shape(t.Elem())
		return s + " | null", object{"anyOf": []object{j, {"type": "null"}}}
	case reflect.Slice, reflect.Array:
		s, j := shape(t.Elem())
		return "Array<" + s + ">", object{"type": "array", "items": j}
	case reflect.Struct:
		if t.PkgPath() == "time" {
			return "string", object{"type": "string", "format": "date-time"}
		}
		fields := object{}
		names := []string{}
		out := "{ "
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			key, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
			if !f.IsExported() || key == "-" {
				continue
			}
			if key == "" {
				key = f.Name
			}
			if q := f.Tag.Get("query"); q != "" {
				key = q
				opts = "omitempty"
			}
			fieldType := f.Type
			if field, ok := reflect.Zero(fieldType).Interface().(optionalField); ok {
				v, _ := field.scalar()
				fieldType = v.Type()
				opts = "omitempty"
			}
			typ, j := shape(fieldType)
			for _, rule := range strings.Split(f.Tag.Get("validate"), ",") {
				k, n, _ := strings.Cut(rule, "=")
				v, err := strconv.Atoi(n)
				if err != nil || (k != "min" && k != "max") {
					continue
				}
				switch j["type"] {
				case "integer":
					j[k+"imum"] = v
				case "string":
					j["x-"+k+"-bytes"] = v
				case "array":
					j[k+"Items"] = v
				}
			}
			fields[key] = j
			out += fmt.Sprintf("%q", key)
			if strings.Contains(opts, "omitempty") {
				out += "?"
			} else {
				names = append(names, key)
			}
			out += ": " + typ + "; "
		}
		j := object{"type": "object", "properties": fields}
		if len(names) > 0 {
			j["required"] = names
		}
		return out + "}", j
	case reflect.String:
		return "string", object{"type": "string"}
	case reflect.Bool:
		return "boolean", object{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint64:
		return "number", object{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return "number", object{"type": "number"}
	default:
		panic("unsupported API type: " + t.String())
	}
}

var parameter = regexp.MustCompile(`\{(\w+)\}`)

//go:embed webkit/*
var runtimeFS embed.FS

func (a *App) Contract(dir string) error {
	root := filepath.Join(dir, "kiln")
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	files, err := runtimeFS.ReadDir("webkit")
	if err != nil {
		return err
	}
	for _, f := range files {
		data, err := runtimeFS.ReadFile("webkit/" + f.Name())
		if err != nil {
			return err
		}
		if err = writeGenerated(filepath.Join(root, f.Name()), data); err != nil {
			return err
		}
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	paths := map[string]object{}
	var code strings.Builder
	code.WriteString(clientBase)
	operations := map[string]bool{}
	for _, r := range a.routes {
		if operations[r.Op] {
			return fmt.Errorf("duplicate operation %q. Give controllers unique names", r.Op)
		}
		operations[r.Op] = true
		in, js := shape(r.Input)
		out, result := shape(r.Output)
		if paths[r.Path] == nil {
			paths[r.Path] = object{}
		}
		parameters := []object{}
		args := []string{}
		for _, v := range parameter.FindAllStringSubmatch(r.Path, -1) {
			parameters = append(parameters, object{"name": v[1], "in": "path", "required": true, "schema": object{"type": "string"}})
			args = append(args, v[1]+": string | number")
		}
		op := object{"operationId": r.Op, "parameters": parameters, "responses": object{fmt.Sprint(r.Status): object{"description": "Success", "content": object{"application/json": object{"schema": result}}}}}
		op["responses"].(object)["default"] = object{"description": "Request failed", "content": object{"application/problem+json": object{"schema": object{"$ref": "#/components/schemas/Problem"}}}}
		if r.Policy != "" {
			op["security"] = []object{{"session": []string{}}, {"bearer": []string{}}}
			op["x-policy"] = r.Policy
		}
		body := "undefined"
		if r.Input != reflect.TypeFor[Empty]() {
			body = "input"
			if r.Method == "GET" || r.Method == "DELETE" {
				args = append(args, "input: "+in+" = {}")
				props := js["properties"].(object)
				names := make([]string, 0, len(props))
				for n := range props {
					names = append(names, n)
				}
				sort.Strings(names)
				for _, n := range names {
					s := props[n]
					parameters = append(parameters, object{"in": "query", "name": n, "schema": s})
				}
				op["parameters"] = parameters
			} else {
				args = append(args, "input: "+in)
				op["requestBody"] = object{"required": true, "content": object{"application/json": object{"schema": js}}}
			}
		}
		paths[r.Path][strings.ToLower(r.Method)] = op
		url := parameter.ReplaceAllString(r.Path, "$$"+"{encodeURIComponent(String($1))}")
		fmt.Fprintf(&code, "  %s: (%s) => request<%s>(%q, \x60%s\x60, %s),\n", r.Op, strings.Join(args, ", "), out, r.Method, url, body)
	}
	code.WriteString("})\n}\nexport const api = client()\n")
	_, problemSchema := shape(reflect.TypeFor[Problem]())
	doc := object{"openapi": "3.1.0", "info": object{"title": "Kiln", "version": "1"}, "paths": paths, "components": object{"schemas": object{"Problem": problemSchema}, "securitySchemes": object{"bearer": object{"type": "http", "scheme": "bearer"}, "session": object{"type": "apiKey", "in": "cookie", "name": "kiln"}}}}
	data, e := json.MarshalIndent(doc, "", "  ")
	if e != nil {
		return e
	}
	for n, b := range map[string]string{"openapi.json": string(data) + "\n", "api.ts": code.String(), "server.ts": serverBase} {
		if e = writeGenerated(filepath.Join(dir, n), []byte(b)); e != nil {
			return e
		}
	}
	return nil
}

func writeGenerated(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return os.WriteFile(path, data, 0644)
}

const clientBase = `// Generated by kiln sync. Edit your Go actions instead.
export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message) }
}
export function client(base = "", headers: Record<string,string> = {}, signal?: () => AbortSignal | undefined) {
  async function request<T>(method: string, path: string, input?: object): Promise<T> {
    const read = method === "GET" || method === "DELETE"
    const params = new URLSearchParams()
    if (read && input) for (const [name,value] of Object.entries(input)) {
      if (value !== undefined && value !== null) params.set(name,String(value))
    }
    const query = params.size ? "?" + params : ""
    const response = await fetch(base + path + query, {
      method, signal:signal?.(), cache: "no-store", redirect:"error", headers: {"Content-Type":"application/json", ...headers},
      body: read ? undefined : JSON.stringify(input ?? {})
    })
    if (!response.ok) throw new ApiError(response.status, (await response.json().catch(()=>({}))).detail || response.statusText)
    return response.json()
  }
  return ({
`
const serverBase = `// Generated by Kiln. Request state is scoped to the current async call chain.
import {request, requestSignal} from "./kiln/request"
import {client} from "./api"
const origin = process.env.API_ORIGIN || "http://127.0.0.1:8080"
export const publicApi = client(origin,{},requestSignal)
export async function serverApi() {
 const cookies = (request().headers.cookie || "").split(";").map(s=>s.trim())
   .filter(s=>/^(kiln|guest)=[A-Za-z0-9_-]+$/.test(s)).join("; ")
 return client(origin, cookies ? {Cookie:cookies} : {},requestSignal)
}
`

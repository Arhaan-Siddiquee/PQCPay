package iso20022

/*
#cgo pkg-config: libxml-2.0
#include <libxml/parser.h>
#include <libxml/c14n.h>
#include <libxml/xmlschemas.h>
#include <stdlib.h>

static void quiet(void *ctx, const char *format, ...) {}
static xmlSchemaPtr compileSchema(const char *xsd, int len){
 xmlInitParser();
 xmlSchemaParserCtxtPtr p = xmlSchemaNewMemParserCtxt(xsd,len);
 if (!p) return NULL;
 xmlSchemaSetParserErrors(p,quiet,quiet,NULL);
 xmlSchemaPtr schema=xmlSchemaParse(p);
 xmlSchemaFreeParserCtxt(p);
 return schema;
}
static int canonical(xmlSchemaPtr schema, const char *data, int len, xmlChar **out){
 xmlDocPtr d=xmlReadMemory(data,len,NULL,"UTF-8",XML_PARSE_NONET|XML_PARSE_NOERROR|XML_PARSE_NOWARNING);
 if(!d) return -1;
 int size=-1;
 xmlSchemaValidCtxtPtr c=xmlSchemaNewValidCtxt(schema);
 if(c){
 xmlSchemaSetValidErrors(c,quiet,quiet,NULL);
 if(!d->intSubset && !d->extSubset && xmlSchemaValidateDoc(c,d)==0)
 size=xmlC14NDocDumpMemory(d,NULL,XML_C14N_1_1,NULL,0,out);
 xmlSchemaFreeValidCtxt(c);
 }
 xmlFreeDoc(d);
 return size;
}
static void releaseXML(xmlChar *p){xmlFree(p);}
*/
import "C"
import (
	_ "embed"
	"errors"
	"unsafe"
)

//go:embed pacs.008.001.08.xsd
var pacs string

//go:embed pain.001.001.09.xsd
var pain string
var schemas = map[string]C.xmlSchemaPtr{Pacs: compile(pacs), Pain: compile(pain)}

func compile(xsd string) C.xmlSchemaPtr {
	p := C.CString(xsd)
	defer C.free(unsafe.Pointer(p))
	s := C.compileSchema(p, C.int(len(xsd)))
	if s == nil {
		panic("invalid embedded schema")
	}
	return s
}
func validateXSD(kind, raw string) ([]byte, error) {
	p := C.CString(raw)
	defer C.free(unsafe.Pointer(p))
	var out *C.xmlChar
	n := C.canonical(schemas[kind], p, C.int(len(raw)), &out)
	if out != nil {
		defer C.releaseXML(out)
	}
	if n <= 0 {
		return nil, errors.New("invalid ISO 20022 document (XSD or canonicalization)")
	}
	return C.GoBytes(unsafe.Pointer(out), n), nil
}

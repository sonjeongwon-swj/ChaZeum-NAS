"""Encode section-relative COFF resource addends for the Go PE linker."""
import struct
from pathlib import Path

def go_resource_object(source, destination):
    b=bytearray(Path(source).read_bytes())
    machine,count,symtab=struct.unpack_from('<HH4xI',b)
    if machine!=0x8664:
        raise ValueError('Expected x64 COFF')
    for i in range(count):
        sec=20+40*i
        if b[sec:sec+8].rstrip(b'\0')!=b'.rsrc':
            continue
        raw,relocs=struct.unpack_from('<II',b,sec+20)
        nr=struct.unpack_from('<H',b,sec+32)[0]
        symbols=struct.unpack_from('<I',b,12)[0]
        base=next(j for j in range(symbols)
                  if b[symtab+18*j:symtab+18*j+8].rstrip(b'\0')==b'.rsrc'
                  and struct.unpack_from('<Ih',b,symtab+18*j+8)==(0,i+1))
        for j in range(nr):
            ent=relocs+10*j
            pos,target,kind=struct.unpack_from('<IIH',b,ent)
            value,section=struct.unpack_from('<Ih',b,symtab+18*target+8)
            if kind!=3 or section!=i+1:
                raise ValueError('Unsupported resource relocation')
            addend=struct.unpack_from('<I',b,raw+pos)[0]
            struct.pack_into('<I',b,raw+pos,value+addend)
            struct.pack_into('<I',b,ent+4,base)
        Path(destination).write_bytes(b)
        return
    raise ValueError('Resource section not found')

def pe_resources(b):
    pe=struct.unpack_from('<I',b,60)[0];assert b[pe:pe+4]==b'PE\0\0'
    machine,count=struct.unpack_from('<HH',b,pe+4);opt=pe+24
    assert machine==0x8664 and struct.unpack_from('<H',b,opt)[0]==0x20b
    size=struct.unpack_from('<H',b,pe+20)[0];pairs=lambda i:struct.unpack_from('<II',b,i)
    sections=[struct.unpack_from('<IIII',b,opt+size+i*40+8) for i in range(count)]
    def offset(rva):
        return next(raw+rva-va for vs,va,rs,raw in sections if va<=rva<va+rs)
    assert pairs(opt+112+8*4)==(0,0),'unexpected signature state for private test'
    rr,length=pairs(opt+112+8*2);root=offset(rr);resources={}
    def walk(rel,path):
        assert 0<=rel<=length-16 and len(path)<=2
        total=sum(struct.unpack_from('<HH',b,root+rel+12))
        for i in range(total):
            key,child=pairs(root+rel+16+i*8)
            if child>>31:
                walk(child&0x7fffffff,(*path,key))
            else:
                assert len(path)==2
                rv,n=pairs(root+child);assert rr<=rv and rv+n<=rr+length
                p=offset(rv);resources[(*path,key)]=b[p:p+n]
    walk(0,())
    return resources

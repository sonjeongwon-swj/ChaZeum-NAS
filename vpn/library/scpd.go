package library

import "strings"

type serviceAction struct {
	name    string
	in, out []string
}

func serviceDescription(kind string) string {
	actions := []serviceAction{
		{"Browse", []string{"ObjectID", "BrowseFlag", "Filter", "StartingIndex", "RequestedCount", "SortCriteria"}, []string{"Result", "NumberReturned", "TotalMatches", "UpdateID"}},
		{"GetSearchCapabilities", nil, []string{"SearchCaps"}}, {"GetSortCapabilities", nil, []string{"SortCaps"}}, {"GetSystemUpdateID", nil, []string{"Id"}},
	}
	if kind == "connection" {
		actions = []serviceAction{
			{"GetProtocolInfo", nil, []string{"Source", "Sink"}}, {"GetCurrentConnectionIDs", nil, []string{"ConnectionIDs"}},
			{"GetCurrentConnectionInfo", []string{"ConnectionID"}, []string{"RcsID", "AVTransportID", "ProtocolInfo", "PeerConnectionManager", "PeerConnectionID", "Direction", "Status"}},
		}
	}
	var list, states strings.Builder
	seen := map[string]bool{}
	for _, a := range actions {
		list.WriteString("<action><name>" + a.name + "</name><argumentList>")
		for _, set := range []struct {
			direction string
			names     []string
		}{{"in", a.in}, {"out", a.out}} {
			for _, name := range set.names {
				key := "A_ARG_TYPE_" + name
				list.WriteString("<argument><name>" + name + "</name><direction>" + set.direction + "</direction><relatedStateVariable>" + key + "</relatedStateVariable></argument>")
				if seen[key] {
					continue
				}
				seen[key] = true
				typ := "string"
				switch name {
				case "StartingIndex", "RequestedCount", "NumberReturned", "TotalMatches", "UpdateID", "Id":
					typ = "ui4"
				case "ConnectionID", "RcsID", "AVTransportID", "PeerConnectionID":
					typ = "i4"
				}
				states.WriteString(`<stateVariable sendEvents="no"><name>` + key + "</name><dataType>" + typ + "</dataType>")
				if name == "BrowseFlag" {
					states.WriteString("<allowedValueList><allowedValue>BrowseMetadata</allowedValue><allowedValue>BrowseDirectChildren</allowedValue></allowedValueList>")
				}
				states.WriteString("</stateVariable>")
			}
		}
		list.WriteString("</argumentList></action>")
	}
	return `<?xml version="1.0" encoding="utf-8"?><scpd xmlns="urn:schemas-upnp-org:service-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><actionList>` + list.String() + "</actionList><serviceStateTable>" + states.String() + "</serviceStateTable></scpd>"
}

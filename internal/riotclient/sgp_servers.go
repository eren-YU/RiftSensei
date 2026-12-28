package riotclient

import (
	"sort"
	"strings"
)

// SGPServer describes a Riot or Tencent League of Legends SGP (Service Gateway Platform) cluster.
// Endpoints are aligned with LeagueAkari's server registry (10 Tencent CN clusters + 16 global servers).
type SGPServer struct {
	ID              string `json:"id"`
	Region          string `json:"region"`
	RSOPlatform     string `json:"rsoPlatform"`
	MatchHistoryURL string `json:"matchHistoryUrl"`
	DisplayNameCn   string `json:"displayNameCn"`
	IsTencent       bool   `json:"isTencent"`
}

// SGPServers maps canonical SGP server IDs to their cluster definitions.
// All endpoints use HTTPS with strict TLS verification (never skip TLS verification for SGP).
var SGPServers = map[string]SGPServer{
	// 10 Tencent CN clusters
	"TENCENT_HN1": {
		ID:              "TENCENT_HN1",
		Region:          "TENCENT",
		RSOPlatform:     "HN1",
		MatchHistoryURL: "https://hn1-k8s-sgp.lol.qq.com:21019",
		DisplayNameCn:   "艾欧尼亚 (电信一)",
		IsTencent:       true,
	},
	"TENCENT_HN10": {
		ID:              "TENCENT_HN10",
		Region:          "TENCENT",
		RSOPlatform:     "HN10",
		MatchHistoryURL: "https://hn10-k8s-sgp.lol.qq.com:21019",
		DisplayNameCn:   "黑色玫瑰 (电信十)",
		IsTencent:       true,
	},
	"TENCENT_TJ100": {
		ID:              "TENCENT_TJ100",
		Region:          "TENCENT",
		RSOPlatform:     "TJ100",
		MatchHistoryURL: "https://tj100-sgp.lol.qq.com:21019",
		DisplayNameCn:   "联盟四区 (TJ100)",
		IsTencent:       true,
	},
	"TENCENT_TJ101": {
		ID:              "TENCENT_TJ101",
		Region:          "TENCENT",
		RSOPlatform:     "TJ101",
		MatchHistoryURL: "https://tj101-sgp.lol.qq.com:21019",
		DisplayNameCn:   "联盟五区 (TJ101)",
		IsTencent:       true,
	},
	"TENCENT_NJ100": {
		ID:              "TENCENT_NJ100",
		Region:          "TENCENT",
		RSOPlatform:     "NJ100",
		MatchHistoryURL: "https://nj100-sgp.lol.qq.com:21019",
		DisplayNameCn:   "联盟一区 (NJ100)",
		IsTencent:       true,
	},
	"TENCENT_GZ100": {
		ID:              "TENCENT_GZ100",
		Region:          "TENCENT",
		RSOPlatform:     "GZ100",
		MatchHistoryURL: "https://gz100-sgp.lol.qq.com:21019",
		DisplayNameCn:   "联盟二区 (GZ100)",
		IsTencent:       true,
	},
	"TENCENT_CQ100": {
		ID:              "TENCENT_CQ100",
		Region:          "TENCENT",
		RSOPlatform:     "CQ100",
		MatchHistoryURL: "https://cq100-sgp.lol.qq.com:21019",
		DisplayNameCn:   "联盟三区 (CQ100)",
		IsTencent:       true,
	},
	"TENCENT_BGP2": {
		ID:              "TENCENT_BGP2",
		Region:          "TENCENT",
		RSOPlatform:     "BGP2",
		MatchHistoryURL: "https://bgp2-k8s-sgp.lol.qq.com:21019",
		DisplayNameCn:   "峡谷之巅 (BGP2)",
		IsTencent:       true,
	},
	"TENCENT_PBE": {
		ID:              "TENCENT_PBE",
		Region:          "TENCENT",
		RSOPlatform:     "PBE",
		MatchHistoryURL: "https://pbe-sgp.lol.qq.com:21019",
		DisplayNameCn:   "国服体验服 (PBE)",
		IsTencent:       true,
	},
	"TENCENT_PREPBE": {
		ID:              "TENCENT_PREPBE",
		Region:          "TENCENT",
		RSOPlatform:     "PREPBE",
		MatchHistoryURL: "https://prepbe-sgp.lol.qq.com:21019",
		DisplayNameCn:   "国服预体验服 (PREPBE)",
		IsTencent:       true,
	},

	// 16 Global Riot servers
	"KR": {
		ID:              "KR",
		Region:          "KR",
		RSOPlatform:     "KR",
		MatchHistoryURL: "https://kr-red.lol.sgp.pvp.net",
		DisplayNameCn:   "韩服 (KR)",
	},
	"EUW": {
		ID:              "EUW",
		Region:          "EUW",
		RSOPlatform:     "EUW1",
		MatchHistoryURL: "https://euw-red.lol.sgp.pvp.net",
		DisplayNameCn:   "欧西 (EUW)",
	},
	"NA1": {
		ID:              "NA1",
		Region:          "NA1",
		RSOPlatform:     "NA1",
		MatchHistoryURL: "https://na-red.lol.sgp.pvp.net",
		DisplayNameCn:   "美服 (NA1)",
	},
	"JP": {
		ID:              "JP",
		Region:          "JP",
		RSOPlatform:     "JP1",
		MatchHistoryURL: "https://jp-red.lol.sgp.pvp.net",
		DisplayNameCn:   "日服 (JP)",
	},
	"TW2": {
		ID:              "TW2",
		Region:          "TW2",
		RSOPlatform:     "TW2",
		MatchHistoryURL: "https://tw2-red.lol.sgp.pvp.net",
		DisplayNameCn:   "台服 (TW2)",
	},
	"SG2": {
		ID:              "SG2",
		Region:          "SG2",
		RSOPlatform:     "SG2",
		MatchHistoryURL: "https://sg2-red.lol.sgp.pvp.net",
		DisplayNameCn:   "新加坡 (SG2)",
	},
	"PH2": {
		ID:              "PH2",
		Region:          "PH2",
		RSOPlatform:     "PH2",
		MatchHistoryURL: "https://ph2-red.lol.sgp.pvp.net",
		DisplayNameCn:   "菲律宾 (PH2)",
	},
	"VN2": {
		ID:              "VN2",
		Region:          "VN2",
		RSOPlatform:     "VN2",
		MatchHistoryURL: "https://vn2-red.lol.sgp.pvp.net",
		DisplayNameCn:   "越南 (VN2)",
	},
	"TH2": {
		ID:              "TH2",
		Region:          "TH2",
		RSOPlatform:     "TH2",
		MatchHistoryURL: "https://th2-red.lol.sgp.pvp.net",
		DisplayNameCn:   "泰国 (TH2)",
	},
	"BR1": {
		ID:              "BR1",
		Region:          "BR1",
		RSOPlatform:     "BR1",
		MatchHistoryURL: "https://br-red.lol.sgp.pvp.net",
		DisplayNameCn:   "巴西 (BR1)",
	},
	"OC1": {
		ID:              "OC1",
		Region:          "OC1",
		RSOPlatform:     "OC1",
		MatchHistoryURL: "https://oc-red.lol.sgp.pvp.net",
		DisplayNameCn:   "大洋洲 (OC1)",
	},
	"TR1": {
		ID:              "TR1",
		Region:          "TR1",
		RSOPlatform:     "TR1",
		MatchHistoryURL: "https://tr-red.lol.sgp.pvp.net",
		DisplayNameCn:   "土耳其 (TR1)",
	},
	"LA1": {
		ID:              "LA1",
		Region:          "LA1",
		RSOPlatform:     "LA1",
		MatchHistoryURL: "https://la1-red.lol.sgp.pvp.net",
		DisplayNameCn:   "拉美北 (LA1)",
	},
	"LA2": {
		ID:              "LA2",
		Region:          "LA2",
		RSOPlatform:     "LA2",
		MatchHistoryURL: "https://la2-red.lol.sgp.pvp.net",
		DisplayNameCn:   "拉美南 (LA2)",
	},
	"RU": {
		ID:              "RU",
		Region:          "RU",
		RSOPlatform:     "RU",
		MatchHistoryURL: "https://ru-red.lol.sgp.pvp.net",
		DisplayNameCn:   "俄服 (RU)",
	},
	"PBE": {
		ID:              "PBE",
		Region:          "PBE",
		RSOPlatform:     "PBE1",
		MatchHistoryURL: "https://pbe-red.lol.sgp.pvp.net",
		DisplayNameCn:   "美服体验服 (PBE)",
	},
}

// globalPlatformAliases normalizes alternate region/platform codes into canonical SGPServers keys.
var globalPlatformAliases = map[string]string{
	"KR":   "KR",
	"KR1":  "KR",
	"EUW":  "EUW",
	"EUW1": "EUW",
	"NA":   "NA1",
	"NA1":  "NA1",
	"JP":   "JP",
	"JP1":  "JP",
	"TW":   "TW2",
	"TW2":  "TW2",
	"SG":   "SG2",
	"SG2":  "SG2",
	"PH":   "PH2",
	"PH2":  "PH2",
	"VN":   "VN2",
	"VN2":  "VN2",
	"TH":   "TH2",
	"TH2":  "TH2",
	"BR":   "BR1",
	"BR1":  "BR1",
	"OC":   "OC1",
	"OCE":  "OC1",
	"OC1":  "OC1",
	"TR":   "TR1",
	"TR1":  "TR1",
	"LA1":  "LA1",
	"LAN":  "LA1",
	"LA2":  "LA2",
	"LAS":  "LA2",
	"RU":   "RU",
	"RU1":  "RU",
	"PBE":  "PBE",
	"PBE1": "PBE",
}

// GetSgpServerId resolves a League region + rsoPlatformId pair into a canonical SGP server ID.
// Examples:
//   - ("TENCENT", "HN1")   -> "TENCENT_HN1"
//   - ("TENCENT", "HN10")  -> "TENCENT_HN10"
//   - ("", "BGP2")         -> "TENCENT_BGP2"
//   - ("TENCENT", "PBE")   -> "TENCENT_PBE"
//   - ("EUW", "EUW1")      -> "EUW"
//   - ("", "JP1")          -> "JP"
//   - ("NA", "NA1")        -> "NA1"
//   - ("PBE", "PBE1")      -> "PBE"
func GetSgpServerId(region, rsoPlatform string) string {
	reg := strings.ToUpper(strings.TrimSpace(region))
	plat := strings.ToUpper(strings.TrimSpace(rsoPlatform))

	if reg == "" && plat == "" {
		return ""
	}

	// Direct canonical match on region (e.g. "TENCENT_HN1", "EUW", "NA1").
	if _, ok := SGPServers[reg]; ok {
		return reg
	}
	if _, ok := SGPServers[plat]; ok && (reg == "" || !strings.HasPrefix(reg, "TENCENT")) {
		return plat
	}

	// Tencent CN region routing.
	if reg == "TENCENT" || reg == "CN" || strings.HasPrefix(reg, "TENCENT_") {
		if plat != "" {
			if strings.HasPrefix(plat, "TENCENT_") {
				if _, ok := SGPServers[plat]; ok {
					return plat
				}
			}
			key := "TENCENT_" + plat
			if _, ok := SGPServers[key]; ok {
				return key
			}
			// Handle PBE1 under Tencent.
			if plat == "PBE1" {
				return "TENCENT_PBE"
			}
		}
		if strings.HasPrefix(reg, "TENCENT_") {
			return reg
		}
		return ""
	}

	// Infer Tencent cluster from platform ID even when region is omitted or generic.
	if plat != "" {
		key := "TENCENT_" + plat
		if _, ok := SGPServers[key]; ok && plat != "PBE" {
			return key
		}
	}
	if reg != "" {
		key := "TENCENT_" + reg
		if _, ok := SGPServers[key]; ok && reg != "PBE" {
			return key
		}
	}

	// Global Riot server alias lookup.
	if plat != "" {
		if id, ok := globalPlatformAliases[plat]; ok {
			return id
		}
	}
	if reg != "" {
		if id, ok := globalPlatformAliases[reg]; ok {
			return id
		}
	}

	return ""
}

// LookupSGPServer returns the SGPServer entry for a canonical server ID (or case-insensitive alias).
func LookupSGPServer(serverId string) (SGPServer, bool) {
	key := strings.ToUpper(strings.TrimSpace(serverId))
	if srv, ok := SGPServers[key]; ok {
		return srv, true
	}
	if resolved := GetSgpServerId(key, ""); resolved != "" {
		srv, ok := SGPServers[resolved]
		return srv, ok
	}
	return SGPServer{}, false
}

// SGPServerURL returns the base match-history HTTPS URL for the given SGP server ID.
func SGPServerURL(serverId string) (string, bool) {
	srv, ok := LookupSGPServer(serverId)
	if !ok {
		return "", false
	}
	return srv.MatchHistoryURL, true
}

// AllSGPServers returns all registered SGP servers sorted deterministically by ID.
func AllSGPServers() []SGPServer {
	out := make([]SGPServer, 0, len(SGPServers))
	for _, srv := range SGPServers {
		out = append(out, srv)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsTencent != out[j].IsTencent {
			return out[i].IsTencent
		}
		return out[i].ID < out[j].ID
	})
	return out
}

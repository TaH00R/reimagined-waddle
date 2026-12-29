package ingest

// Group is an editorial browse group filled from one or more source clades.
type Group struct {
	Name   string
	Clades []Clade
}

// Clade is a taxon known to OBIS and how many of its species to import.
type Clade struct {
	Name    string
	Quota   int
	AphiaID int // set when the name alone is ambiguous
}

// Groups defines the imported sample. Species are ranked within each clade by
// how widely Wikipedia covers them, so this favours well-known animals and is
// not a statistical sample of aquatic life. Birds are out of scope.
var Groups = []Group{
	{"Sharks", []Clade{{Name: "Selachii", Quota: 45}}},
	{"Rays and chimaeras", []Clade{{Name: "Batoidea", Quota: 25}, {Name: "Holocephali", Quota: 4}}},
	{"Bony fishes", []Clade{{Name: "Teleostei", Quota: 140}, {Name: "Coelacanthiformes", Quota: 2}, {Name: "Chondrostei", Quota: 4}}},
	{"Jawless fishes", []Clade{{Name: "Petromyzonti", Quota: 3}, {Name: "Myxini", Quota: 2}}},
	{"Whales and dolphins", []Clade{{Name: "Cetacea", Quota: 40}}},
	{"Seals and sea cows", []Clade{{Name: "Pinnipedia", Quota: 18}, {Name: "Sirenia", Quota: 4}}},
	{"Reptiles", []Clade{{Name: "Testudines", Quota: 8}, {Name: "Hydrophiinae", Quota: 6}}},
	{"Octopus, squid and nautilus", []Clade{{Name: "Cephalopoda", Quota: 45}}},
	{"Snails, slugs and chitons", []Clade{{Name: "Gastropoda", Quota: 40}, {Name: "Polyplacophora", Quota: 5}}},
	{"Clams and mussels", []Clade{{Name: "Bivalvia", Quota: 28}}},
	{"Crabs, lobsters and shrimp", []Clade{{Name: "Decapoda", Quota: 55}, {Name: "Euphausiacea", Quota: 4}, {Name: "Cirripedia", Quota: 8}, {Name: "Isopoda", Quota: 5}, {Name: "Stomatopoda", Quota: 4}}},
	{"Horseshoe crabs and sea spiders", []Clade{{Name: "Xiphosurida", Quota: 4}, {Name: "Pycnogonida", Quota: 3}}},
	{"Sea stars, urchins and cucumbers", []Clade{{Name: "Asteroidea", Quota: 28}, {Name: "Echinoidea", Quota: 20}, {Name: "Holothuroidea", Quota: 14}, {Name: "Ophiuroidea", Quota: 8}, {Name: "Crinoidea", Quota: 4}}},
	{"Jellyfish and comb jellies", []Clade{{Name: "Scyphozoa", Quota: 16}, {Name: "Cubozoa", Quota: 4}, {Name: "Hydrozoa", Quota: 10}, {Name: "Ctenophora", Quota: 6, AphiaID: 1248}}},
	{"Corals and anemones", []Clade{{Name: "Anthozoa", Quota: 38}}},
	{"Sponges", []Clade{{Name: "Porifera", Quota: 16}}},
	{"Worms", []Clade{{Name: "Polychaeta", Quota: 16}}},
	{"Sea squirts and lancelets", []Clade{{Name: "Ascidiacea", Quota: 10}, {Name: "Leptocardii", Quota: 1}}},
}

// FreshGroup is a GBIF clade searched for species recorded in fresh water.
type FreshGroup struct {
	Name  string
	Key   int // GBIF backbone key
	Quota int
}

// FreshGroups covers what WoRMS, a marine register, leaves out. Amphibians and
// other animals that also live on land qualify when GBIF lists fresh water
// among their habitats.
var FreshGroups = []FreshGroup{
	{"Amphibians", 131, 32},
	{"Bony fishes", 1153, 22},      // Cypriniformes
	{"Bony fishes", 708, 14},       // Siluriformes
	{"Bony fishes", 537, 10},       // Characiformes
	{"Bony fishes", 587, 14},       // Perciformes
	{"Bony fishes", 547, 8},        // Cyprinodontiformes
	{"Bony fishes", 1069, 5},       // Osteoglossiformes
	{"Bony fishes", 548, 3},        // Esociformes
	{"Bony fishes", 1103, 3},       // Acipenseriformes
	{"Bony fishes", 1313, 8},       // Salmoniformes
	{"Reptiles", 11418114, 14},     // Testudines
	{"Reptiles", 11493978, 10},     // Crocodylia
	{"Freshwater mammals", 359, 8}, // Mammalia
	{"Clams and mussels", 9301143, 6},
	{"Crabs, lobsters and shrimp", 637, 10},
}

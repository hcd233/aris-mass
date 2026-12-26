package modelsdev

import "time"

const (
	catalogLoadTimeout = 30 * time.Second

	modelsField      = "models"
	costField        = "cost"
	textField        = "text"
	multipliersField = "multipliers"
	inputField       = "input"
	outputField      = "output"
	unitField        = "unit"
	priceField       = "price"
	cacheField       = "cache"
	reasoningField   = "reasoning"
	overridesField   = "overrides"
	factorField      = "factor"
	whenField        = "when"
	contextField     = "context"
	equalsField      = "equals"
	inField          = "in"

	exponentMarkers  = "eE"
	nonZeroDigits    = "123456789"
	decimalBase      = 10
	cache5m          = "5m"
	cache1h          = "1h"
	cache30m         = "30m"
	cache12h         = "12h"
	cachePair1h      = "5m+1h"
	cachePair12h     = "30m+12h"
	scalarWrite      = "number"
	greaterThan      = "gt"
	atLeast          = "gte"
	batchField       = "batch"
	serviceTierField = "service_tier"
	regionField      = "region"
	globalRegion     = "global"
	negatedField     = "not"
	audioCost        = "audio"
	imageCost        = "image"
	videoCost        = "video"
	searchCost       = "web_search"
	trueLiteral      = "true"
	pdfMIME          = "application/pdf"
)

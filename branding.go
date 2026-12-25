package hyperbrowser

// BrandingProfile describes a site's visual identity. Fields are empty when the
// page did not show them.
type BrandingProfile struct {
	// ColorScheme is "light" or "dark".
	ColorScheme  string                `json:"colorScheme"`
	Colors       *BrandingColors       `json:"colors"`
	Fonts        []BrandingFont        `json:"fonts"`
	Typography   *BrandingTypography   `json:"typography"`
	Spacing      *BrandingSpacing      `json:"spacing"`
	Components   *BrandingComponents   `json:"components"`
	Images       *BrandingImages       `json:"images"`
	Personality  *BrandingPersonality  `json:"personality"`
	DesignSystem *BrandingDesignSystem `json:"designSystem"`
	Confidence   *BrandingConfidence   `json:"confidence"`
}

// BrandingColors are CSS colors by role.
type BrandingColors struct {
	Primary       string `json:"primary"`
	Secondary     string `json:"secondary"`
	Accent        string `json:"accent"`
	Background    string `json:"background"`
	TextPrimary   string `json:"textPrimary"`
	TextSecondary string `json:"textSecondary"`
	Link          string `json:"link"`
	Success       string `json:"success"`
	Warning       string `json:"warning"`
	Error         string `json:"error"`
}

// BrandingFont is a font and what it is used for, such as "heading" or "body".
type BrandingFont struct {
	Family string `json:"family"`
	Role   string `json:"role"`
}

// BrandingTypography describes the text styles.
type BrandingTypography struct {
	FontFamilies struct {
		Primary string `json:"primary"`
		Heading string `json:"heading"`
		Code    string `json:"code"`
	} `json:"fontFamilies"`
	FontStacks struct {
		Primary   []string `json:"primary"`
		Heading   []string `json:"heading"`
		Body      []string `json:"body"`
		Paragraph []string `json:"paragraph"`
	} `json:"fontStacks"`
	FontSizes struct {
		H1    string `json:"h1"`
		H2    string `json:"h2"`
		H3    string `json:"h3"`
		Body  string `json:"body"`
		Small string `json:"small"`
	} `json:"fontSizes"`
	LineHeights map[string]*float64 `json:"lineHeights"`
	FontWeights map[string]*float64 `json:"fontWeights"`
}

// BrandingSpacing describes the layout, in pixels.
type BrandingSpacing struct {
	BaseUnit     *float64            `json:"baseUnit"`
	BorderRadius string              `json:"borderRadius"`
	Padding      map[string]*float64 `json:"padding"`
	Margins      map[string]*float64 `json:"margins"`
	GridGutter   *float64            `json:"gridGutter"`
}

// BrandingCorners is a radius per corner.
type BrandingCorners struct {
	TopLeft     string `json:"topLeft"`
	TopRight    string `json:"topRight"`
	BottomRight string `json:"bottomRight"`
	BottomLeft  string `json:"bottomLeft"`
}

// BrandingControl is the style of a button or an input.
type BrandingControl struct {
	Background  string `json:"background"`
	TextColor   string `json:"textColor"`
	BorderColor string `json:"borderColor"`
	// FocusBorderColor is set for inputs only.
	FocusBorderColor    string           `json:"focusBorderColor"`
	BorderRadius        string           `json:"borderRadius"`
	BorderRadiusCorners *BrandingCorners `json:"borderRadiusCorners"`
	Shadow              string           `json:"shadow"`
}

// BrandingComponents are the styles of common controls.
type BrandingComponents struct {
	ButtonPrimary   *BrandingControl `json:"buttonPrimary"`
	ButtonSecondary *BrandingControl `json:"buttonSecondary"`
	Input           *BrandingControl `json:"input"`
}

// BrandingImages are URLs of the brand's images.
type BrandingImages struct {
	Logo     string `json:"logo"`
	LogoHref string `json:"logoHref"`
	LogoAlt  string `json:"logoAlt"`
	Favicon  string `json:"favicon"`
	OGImage  string `json:"ogImage"`
}

// BrandingPersonality is how the brand comes across.
type BrandingPersonality struct {
	Tone           string `json:"tone"`
	Energy         string `json:"energy"`
	TargetAudience string `json:"targetAudience"`
}

// BrandingDesignSystem is what the site appears to be built with.
type BrandingDesignSystem struct {
	Framework        string `json:"framework"`
	ComponentLibrary string `json:"componentLibrary"`
}

// BrandingConfidence is how sure the result is, from 0 to 1.
type BrandingConfidence struct {
	Buttons *float64 `json:"buttons"`
	Colors  *float64 `json:"colors"`
	Overall *float64 `json:"overall"`
}

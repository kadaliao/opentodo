package icons

// Category is a group of the list-icon picker: its name and its items.
type Category struct {
	Name  string
	Items []string
}

// SymbolCatalog are the SF Symbols the Swift list editor offers, by
// category, in its order (ListIconCatalog.swift in apple/OpenTodoKit). Draw
// one with Get(NameFor(name)); a list stores the one picked as "sf:<name>".
// catalog_test.go checks this stays a copy of the Swift one.
var SymbolCatalog = []Category{
	{Name: "常用", Items: []string{
		"list.bullet", "checklist", "checkmark.circle", "star", "flag", "bookmark", "pin", "bell",
		"tray", "archivebox", "folder", "doc.text", "calendar", "clock", "lightbulb", "target",
		"flame", "bolt", "heart", "tag", "paperplane", "link", "square.stack", "rectangle.stack",
	}},
	{Name: "工作", Items: []string{
		"briefcase", "laptopcomputer", "desktopcomputer", "keyboard", "terminal", "chart.bar",
		"chart.pie", "chart.line.uptrend.xyaxis", "building.2", "person.2", "person.3", "envelope",
		"phone", "video", "paperclip", "pencil", "highlighter", "hammer", "wrench.and.screwdriver",
		"gearshape", "megaphone", "printer", "signature", "doc.on.clipboard", "cube", "server.rack",
	}},
	{Name: "学习", Items: []string{
		"book", "books.vertical", "book.closed", "text.book.closed", "character.book.closed",
		"graduationcap", "brain.head.profile", "brain", "atom", "flask", "testtube.2", "function",
		"sum", "x.squareroot", "globe", "character.bubble", "pencil.and.ruler", "ruler", "backpack",
		"studentdesk", "magnifyingglass", "puzzlepiece", "quote.opening", "abc",
	}},
	{Name: "生活", Items: []string{
		"house", "cart", "bag", "basket", "bed.double", "sofa", "washer", "fork.knife",
		"cup.and.saucer", "frying.pan", "refrigerator", "lamp.desk", "pawprint", "dog", "cat",
		"figure.2.and.child.holdinghands", "gift", "birthday.cake", "cross.case", "pills",
		"stethoscope", "tshirt", "key", "shippingbox", "scissors", "trash", "lightbulb.2", "powerplug",
	}},
	{Name: "运动", Items: []string{
		"figure.run", "figure.walk", "figure.yoga", "figure.mind.and.body", "figure.hiking",
		"figure.pool.swim", "figure.outdoor.cycle", "bicycle", "dumbbell", "soccerball", "basketball",
		"tennis.racket", "figure.badminton", "figure.skiing.downhill", "sportscourt", "trophy",
		"medal", "stopwatch", "heart.text.square", "drop", "moon.zzz", "bed.double.circle",
	}},
	{Name: "出行", Items: []string{
		"airplane", "car", "tram", "bus", "sailboat", "ferry", "scooter", "fuelpump", "map",
		"mappin.and.ellipse", "location", "signpost.right", "suitcase", "suitcase.rolling",
		"globe.asia.australia", "globe.americas", "tent", "mountain.2", "beach.umbrella",
		"ticket", "building.columns", "camera", "binoculars", "parkingsign",
	}},
	{Name: "爱好", Items: []string{
		"paintpalette", "paintbrush", "pencil.and.scribble", "music.note", "music.mic", "guitars",
		"pianokeys", "headphones", "mic", "gamecontroller", "film", "tv", "photo", "theatermasks",
		"dice", "popcorn", "sparkles", "camera.aperture", "book.pages", "leaf", "scissors.badge.ellipsis",
		"wand.and.stars",
	}},
	{Name: "财务", Items: []string{
		"dollarsign.circle", "yensign.circle", "eurosign.circle", "creditcard", "banknote",
		"wallet.pass", "giftcard", "chart.line.downtrend.xyaxis", "percent", "bitcoinsign.circle",
		"building.columns.circle", "storefront", "cart.badge.plus", "receipt", "doc.text.magnifyingglass",
		"chart.bar.xaxis",
	}},
	{Name: "自然", Items: []string{
		"sun.max", "moon", "moon.stars", "cloud", "cloud.rain", "cloud.sun", "snowflake", "wind",
		"umbrella", "rainbow", "leaf", "tree", "camera.macro", "laurel.leading", "drop", "flame",
		"tortoise", "hare", "fish", "bird", "ladybug", "ant", "lizard", "globe.europe.africa",
	}},
	{Name: "符号", Items: []string{
		"circle", "square", "triangle", "diamond", "hexagon", "seal", "shield", "crown",
		"star.circle", "heart.circle", "bolt.circle", "exclamationmark.triangle", "questionmark.circle",
		"info.circle", "infinity", "number", "at", "sparkle", "asterisk", "plus.circle", "lock",
		"eye", "hand.thumbsup", "face.smiling",
	}},
}

// EmojiCatalog are the emoji it offers, by category, in its order. Some
// carry a variation selector (U+FE0F) or join several emoji with zero-width
// joiners (U+200D): the strings are copied as they are, byte for byte.
var EmojiCatalog = []Category{
	{Name: "常用", Items: []string{
		"📋", "📌", "⭐️", "🎯", "✅", "💡", "🔥", "📅", "🗂️", "📝", "🔖", "🏷️",
		"📥", "📤", "⏰", "🔔", "🚩", "💯",
	}},
	{Name: "工作", Items: []string{
		"💼", "💻", "🖥️", "⌨️", "📊", "📈", "📉", "📁", "📎", "✏️", "🖊️", "📞",
		"📧", "🗓️", "🧾", "🏢", "🤝", "📣", "⚙️", "🔧", "🛠️", "🧑‍💻", "📦", "🗃️",
	}},
	{Name: "学习", Items: []string{
		"📚", "📖", "🎓", "🧠", "🔬", "🧪", "🧮", "📐", "🌍", "🗣️", "✍️", "🎒",
		"🏫", "📓", "🔤", "🔭", "🧑‍🏫", "📜",
	}},
	{Name: "生活", Items: []string{
		"🏠", "🛒", "🧹", "🧺", "🛏️", "🪴", "🐶", "🐱", "👶", "👨‍👩‍👧", "🎁", "💊",
		"🏥", "🦷", "💇", "👕", "🔑", "🧴", "🛁", "🧸", "💐", "🕯️",
	}},
	{Name: "运动", Items: []string{
		"🏃", "💪", "🧘", "🚴", "🏊", "⚽️", "🏀", "🎾", "🏸", "🏓", "⛰️", "🥾",
		"🏋️", "⛷️", "🧗", "🤸", "😴", "💧",
	}},
	{Name: "饮食", Items: []string{
		"🍎", "🥗", "🍳", "🍜", "🍕", "🍰", "☕️", "🍵", "🍷", "🥤", "🍚", "🥦",
		"🍓", "🧁", "🍱", "🥟", "🍺", "🥛",
	}},
	{Name: "出行", Items: []string{
		"✈️", "🚗", "🚆", "🚲", "🗺️", "🧳", "🏖️", "🏕️", "🏔️", "🚢", "🎫", "🏨",
		"🚇", "🛵", "⛽️", "🗼", "🏯", "🌏",
	}},
	{Name: "爱好", Items: []string{
		"🎨", "🎵", "🎸", "🎹", "🎮", "🎬", "📷", "🎲", "🧩", "🎤", "🎧", "📺",
		"🎭", "🧶", "🪡", "🎻", "📸", "🎣",
	}},
	{Name: "财务", Items: []string{
		"💰", "💳", "💵", "🏦", "🪙", "🧧", "💎", "🛍️", "💹", "🧾", "🐷", "📒",
	}},
	{Name: "自然", Items: []string{
		"🌱", "🌸", "🌻", "🌳", "🍀", "🌙", "☀️", "🌈", "❄️", "🌊", "🍁", "🌵",
		"🐟", "🦋", "🐝", "🌷", "⛅️", "🌕",
	}},
	{Name: "心情", Items: []string{
		"❤️", "🧡", "💛", "💚", "💙", "💜", "🖤", "🤍", "😀", "😎", "🥳", "🤔",
		"🙏", "👍", "🎉", "✨", "⚡️", "❗️", "❓", "💤", "🌟", "🫶",
	}},
}

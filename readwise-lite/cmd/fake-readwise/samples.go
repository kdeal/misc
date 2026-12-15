package main

import "strings"

// One long essay for scrolling, short pieces for the no-scroll case and
// enough documents to cross the Kindle app's twelve-item page boundary.
func samples() []document {
	docs := []document{
		{ID: "tide", Title: "The hour between tides", Author: "Mara Ellis", Location: "later", HTML: tide},
		{ID: "night", Title: "A field guide to the night train", Author: "Theo Park", Location: "shortlist", Progress: 0.38, HTML: night},
		{ID: "blue", Title: "How to keep a blue notebook", Author: "Ada Finch", Location: "new", HTML: "<p>Leave the first four pages blank for an index. Number the rest as you go. At the end of the week, give each discovery a name and a place in the front of the book.</p>"},
		{ID: "river", Title: "A river runs under the city", Author: "Elian Woods", Location: "later", Progress: 0.64, HTML: river},
		{ID: "apples", Title: "The orchard at the edge of town", Author: "Nina Bell", Location: "new", HTML: "<p>When the school closed, the gardener left a map of the apple trees in the library. Every October, a new set of initials appears beside the names of the varieties.</p>"},
		{ID: "type", Title: "The life of a letterpress", Author: "Theo Park", Location: "archive", Progress: 1, HTML: "<p>When we lifted the press from the shop floor, we found a small graveyard of commas and a single perfect <em>Q</em>.</p>"},
		{ID: "swifts", Title: "Where swifts sleep", Author: "Mara Ellis", Location: "shortlist", HTML: "<p>The last swifts climb until the sky seems empty. At dawn, the same black crescents sweep back over the chimney pots.</p>"},
		{ID: "clay", Title: "Clay, ash and a little salt", Author: "Ada Finch", Location: "new", HTML: "<p>Each small bowl carries a record of its place in the kiln. The side that faced the fire is the color of burnt sugar.</p>"},
		{ID: "atlas", Title: "The atlas in the attic", Author: "Elian Woods", Location: "later", HTML: "<p>The map fell open to the same page each time. Someone had traced the railway line across the hills so often the paper had worn thin.</p>"},
		{ID: "reed", Title: "An instrument made of grass", Author: "Nina Bell", Location: "archive", Progress: 1, HTML: "<p>My grandfather could turn a blade of grass into a whistle. His secret was to leave just enough space between the thumbs for a narrow ribbon of air.</p>"},
		{ID: "frost", Title: "A window full of winter", Author: "Ada Finch", Location: "new", HTML: "<p>At seven the first branches of frost reached the center of the glass. By eight the sun had pruned them to the edges.</p>"},
		{ID: "bread", Title: "A loaf for the ferry", Author: "Theo Park", Location: "shortlist", HTML: "<p>The baker knows the timetable by heart. On Saturdays the first loaf comes out just as the ferry ties up at the pier.</p>"},
		{ID: "radio", Title: "The last weather broadcast", Author: "Mara Ellis", Location: "later", HTML: "<p>At midnight we listened to the shipping forecast. The voice moved from sea to sea, naming each patch of darkness in turn.</p>"},
	}
	for i := range docs {
		docs[i].Tags = map[string]tag{}
		docs[i].Category = "article"
		docs[i].Words = len(strings.Fields(docs[i].HTML))
	}
	docs[0].Tags["field-notes"] = tag{Name: "Field notes"}
	return docs
}

const tide = `
<p>At six in the morning the harbor is missing. The fishing boats lie tilted in the mud, their ropes hanging slack from the quay. Out beyond the breakwater, a thin line of silver marks the place where the sea has gone.</p>
<p>I have come to walk to an island that spends most of the day beyond reach. There is a path out to it, marked on the chart by a row of small black dots. At high water the dots are under twelve feet of sea.</p>
<h2>A road made of shells</h2>
<p>From the end of the slipway the first stretch looks like a country lane. Two pale tracks curve away across the flats, divided by a ridge of broken shell. The tracks belong to the tractor that carries supplies to the lighthouse.</p>
<p>Beside the first marker post I stop to listen. There is a sound like rain on paper, though the sky is clear. Thousands of tiny burrows are draining into the sand. Each one releases a bubble of air and a grain or two of grit.</p>
<p>For a while I try to keep my boots dry. Then the road crosses a shallow channel and I give up. The water is warm where it has stood overnight in the hollows and cold where it is still running toward the open sea.</p>
<blockquote>At low tide you can see the shape of every current that passed through here in the dark.</blockquote>
<p>On the far side of the channel the sand is pleated into ridges. I lay my hand across them. The distance from one crest to the next is almost exactly the span from my thumb to my little finger.</p>
<h2>The keeper’s garden</h2>
<p>The island rises so gently that I miss the moment I arrive. I notice a clump of grass, then a stone wall, then a gate with a white enamel sign asking visitors to close it behind them.</p>
<p>In the shelter of the wall someone has planted potatoes. Their leaves are dark and glossy with dew. Four rows of onions lean in the same direction, away from the prevailing wind. A pair of old boots stands beside the rain barrel.</p>
<p>The last lighthouse keeper left thirty years ago. The lamp is automatic now, and the cottage is used by a succession of volunteers who count nesting birds. Each spring they plant a garden for the people who will come after them.</p>
<p>Inside the porch, a ruled notebook records the small transactions of the season. Two boxes of seed potatoes arrived in March. The first radishes were pulled in May. In June a rabbit appeared, an event important enough to earn three lines and a sketch.</p>
<h2>Turning water</h2>
<p>I eat my breakfast on the warm stone step. From here the town looks close enough to hear the market opening, but all I can pick out is the clink of a loose halyard against a mast.</p>
<p>A dark thread has appeared at the edge of the flats. I watch it travel inland along the channel I crossed earlier. At first it seems to move no faster than a person walking. Then it reaches a fork and runs in two directions at once.</p>
<p>By the time I reach the gate, the silver line on the horizon has widened into a band of blue. I close the latch and start back along the posts.</p>
<p>The walk home takes half as long. The familiar ridges are smooth beneath a film of water. A gull stands in the tractor track, watching a little shoal of fish explore the road ahead of me.</p>
<p>From the quay I turn around for one last look. The island has drawn away from the town again. Only the tops of the marker posts remain, like a row of small black dots on a chart.</p>`

const night = `
<p>Book the upper berth for a view of the station clocks. Book the lower one for the company of strangers who keep odd hours. Either way, bring a paper map. The small blue dot on a phone screen will tell you where you are, but a fold in the map tells you how far you have come.</p>
<h2>Before departure</h2>
<p>At the station, look for the diagram of the train. Somewhere among the squares representing coaches is a tiny drawing of a cup and saucer. Remember which way it lies from your compartment. In the morning, before the sun comes up, this will be the most important fact about the train.</p>
<p>Fill your water bottle. Buy something for breakfast that can survive a night in a warm room. A pear is a good choice if you can keep it from rolling across the floor. There is usually a little net above the pillow for this purpose.</p>
<h2>After dark</h2>
<p>Once the beds are made the carriage becomes a village of six houses, each with a little rectangle of light spilling into the corridor. You can tell which houses have children by the shoes lined up outside the door.</p>
<p>Set your watch to the time at your destination. Leave the blind open a finger’s width. In the middle of the night you might wake to the sight of a freight yard, a snowbound platform, or a kitchen window with someone bent over a sink.</p>
<p>There will be a stop that takes longer than you expect. Listen for the low thump of the couplings. Part of your train may be setting off in a different direction. In the morning you will find that the last carriage has become the first.</p>
<h2>At first light</h2>
<p>Go for coffee while the corridor is still empty. Take your map with you. Find a seat on the side where the sun is coming up, unfold the next panel, and watch the names on the page turn into places.</p>`

const river = `
<p>Follow the bend of the old market street. Under the paving stones, the stream that once turned the mill still runs toward the harbor. For a few blocks its course is easy to trace. The backs of the shops line up like houses along a canal.</p>
<p>Then the stream slips under the railway station, and the trail goes cold.</p>
<h2>Reading the street</h2>
<p>On a rainy Tuesday I met a surveyor named June outside the ticket office. She carried a roll of drawings and a pencil with a rubber band wound around it to keep it from sliding off the hood of her car.</p>
<p>We spread the drawings out on a bench. The first was a map of the town before the railway came. A narrow line of blue ran through the middle of what is now the main concourse. The second showed the brick arch that carried the tracks over the water.</p>
<p>June laid one drawing on top of the other and held them up to the light. The arch, she said, was still there. Over the years the city had simply added more arches at either end.</p>
<h2>A small patch of green</h2>
<p>We crossed the station and came out by the bicycle racks. Across the road, between two warehouses, a strip of grass ran downhill toward the docks. The city had tried twice to put a building on it. Both times the ground proved too soft.</p>
<p>Halfway down the slope a grate was set into the pavement. June stood beside it and waited for a gap in the traffic. In the sudden quiet I heard water tumbling over a step, a hollow sound with a little echo behind it.</p>
<p>Three streets later the river came out into daylight. It was barely wide enough to float a paper boat. A pair of ducks were asleep on the bank, their heads tucked into the soft feathers of their backs.</p>`

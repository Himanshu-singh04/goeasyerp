package salesposting

import "github.com/hansjlachmann/goeasyerp/backend/business-logic/postingevents"

// Events of the sales posting (codeunit 80) that extension apps subscribe to (see
// foundation/events). Both run inside the posting's transaction: a subscriber's error stops
// the posting and nothing of it is saved. They also run for an order a drop shipment posts
// along with the order linked to it (DropShipment); package postingevents defines them.

// BeforePost is what OnBeforePost passes
type BeforePost = postingevents.BeforeSalesPost

// AfterPost is what OnAfterPost passes
type AfterPost = postingevents.AfterSalesPost

var (
	// OnBeforePost: a sales document is about to be posted
	OnBeforePost = postingevents.OnBeforeSalesPost
	// OnAfterPost: a sales document was posted
	OnAfterPost = postingevents.OnAfterSalesPost
)

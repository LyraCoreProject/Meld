// Reasons shared by the menus and actions that also open from other places.
export const realmTerrain = 'The Realm keeps its old ground, water and collision. Creatures will not follow these changes.'
export const realmPublish = 'You can save this world as a .wmap file. New worlds cannot be published to a LyraCore Realm.'
export const realmSQL = 'SQL imports and exports are unavailable on a LyraCore Realm.'
export const realmObjects = 'Object templates, loot and pages cannot be edited on a LyraCore Realm.'
export const realmQuests = 'Quests cannot be edited on a LyraCore Realm.'

const noServer = 'Meld cannot control a LyraCore Realm.'
const noEditor = 'This editor cannot save changes to a LyraCore Realm.'
export const realmUnavailable = new Map<string, string>([
	['Compile to Server', realmTerrain],
	['Compile to CMaNGOS Server', realmTerrain],
	['Export Spawn SQL…', realmSQL],
	['Start Server', noServer],
	['Stop Server', noServer],
	['Restart Server', noServer],
	['Connect to External Database…', 'Disconnect the Realm before connecting to an external database.'],
	['Game Objects…', realmObjects],
	['Quests…', realmQuests],
	['Characters and Accounts…', noEditor],
	['Zones…', noEditor],
	['Portals and Area Triggers…', 'Moving a portal only in the client would break it on the Realm.'],
	['Graveyards…', noEditor],
	['Flight Paths…', noEditor],
	['Transports (Boats and Zeppelins)…', noEditor],
	['Lifts and Elevators…', noEditor],
	["Server's mmaps (its own navmesh, for a compiled region)", 'Realm movement maps are unavailable.'],
	['Transports (boats and zeppelins)', 'Realm transport routes are unavailable.'],
])

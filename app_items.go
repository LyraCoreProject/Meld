package main

import (
	"errors"
	"os"

	"Meld/internal/mpq"
	"Meld/internal/records"
	"Meld/internal/vmangos"
)

// SearchItems lists up to 100 item templates whose name has text in it (or whose entry it is).
func (a *App) SearchItems(text string) ([]vmangos.ItemRef, error) {
	if realm, err := a.lyraRealm(); err != nil {
		return nil, err
	} else if realm != nil {
		return vmangos.SearchLyraItems(realm, text, "name", false, 100)
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.SearchItems(server, text, 100)
}

// SearchItemsSorted is SearchItems ordered by sort ("name", "entry", "quality", "itemLevel",
// "requiredLevel" or "dps"), descending when desc, and narrowed to the items introduced in content
// patch (-1 for any; with a patch, an empty text lists them all), for the Item Editor's list. A
// LyraCore realm's items have no content patch, so its search ignores patch.
func (a *App) SearchItemsSorted(text, sort string, desc bool, patch int) ([]vmangos.ItemRef, error) {
	if realm, err := a.lyraRealm(); err != nil {
		return nil, err
	} else if realm != nil {
		return vmangos.SearchLyraItems(realm, text, sort, desc, 100)
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.SearchItemsSorted(server, text, sort, desc, patch, 100)
}

// ItemPatches lists the content patches that introduced items, for the Item Editor's patch filter:
// none for a LyraCore realm, whose items have no content patch.
func (a *App) ItemPatches() ([]int, error) {
	if realm, err := a.lyraRealm(); err != nil || realm != nil {
		return nil, err
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.ItemPatches(server)
}

// ReadItem reads an item template's row, every column by name, for the Shop tab's tooltips.
func (a *App) ReadItem(entry int) (map[string]string, error) {
	if realm, err := a.lyraRealm(); err != nil {
		return nil, err
	} else if realm != nil {
		return vmangos.ReadLyraItem(realm, entry)
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.ReadItem(server, entry)
}

// ItemIcons gives the inventory icon (a name under Interface\Icons) of each item display.
func (a *App) ItemIcons(displays []int) (map[int]string, error) {
	dataDir, err := a.clientDataDir()
	if err != nil {
		return nil, err
	}
	return vmangos.ItemIcons(dataDir, displays)
}

// ItemSets gives the client's item sets (ItemSet.dbc) of the given IDs, for the tooltips' set block (#355).
func (a *App) ItemSets(ids []int) ([]vmangos.ItemSet, error) {
	dataDir, err := a.clientDataDir()
	if err != nil {
		return nil, err
	}
	return vmangos.ItemSets(dataDir, ids)
}

// ReadItemTemplate reads an item template's row (its newest patch) for the item editor (#353).
func (a *App) ReadItemTemplate(entry int) (vmangos.TemplateRecord, error) {
	if realm, err := a.lyraRealm(); err != nil {
		return vmangos.TemplateRecord{}, err
	} else if realm != nil {
		return vmangos.ReadLyraItemTemplate(realm, entry)
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return vmangos.TemplateRecord{}, err
	}
	return vmangos.ReadItemTemplate(server, entry)
}

// SaveItem returns the SQL or reducer arguments written, unsupported values, or a Refusal.
func (a *App) SaveItem(entry, patch int, values map[string]string) (TemplateSaved, error) {
	if realm, err := a.lyraRealm(); err != nil {
		return TemplateSaved{}, err
	} else if realm != nil {
		if a.sandboxed() {
			return TemplateSaved{}, errSandboxed
		}
		res, err := vmangos.SaveLyraItem(realm, entry, values)
		if err == nil && res.Changed > 0 {
			a.stale.AddItem(uint32(entry))
			a.forgetStale()
		}
		saved, err := templateSaved(res.SQL, err)
		saved.Live, saved.Skipped = res.Live, res.Skipped
		return saved, err
	}
	server, _, err := a.serverForWrite()
	if err != nil {
		return TemplateSaved{}, err
	}
	return templateSaved(records.SaveItem(a.recordHost(server, ""), entry, patch, values))
}

// CreateItem adds an item named name, a copy of item base (or a plain junk item for 0), and returns
// its entry and any values the realm could not copy.
func (a *App) CreateItem(base int, name string) (vmangos.ItemCreation, error) {
	if realm, err := a.lyraRealm(); err != nil {
		return vmangos.ItemCreation{}, err
	} else if realm != nil {
		if a.sandboxed() {
			return vmangos.ItemCreation{}, errSandboxed
		}
		return vmangos.CreateLyraItemWithReport(realm, base, name)
	}
	server, _, err := a.serverForWrite()
	if err != nil {
		return vmangos.ItemCreation{}, err
	}
	entry, err := records.CreateItem(a.recordHost(server, ""), base, name)
	return vmangos.ItemCreation{Entry: entry}, err
}

// PlanItemDelete lists what deleting item entry removes and leaves dangling, changing nothing.
func (a *App) PlanItemDelete(entry int) (vmangos.ItemDeletePlan, error) {
	if a.LyraCore().URL != "" {
		return vmangos.ItemDeletePlan{}, errors.New("deleting an item is not supported on a LyraCore realm; its Operator reducers have no item delete")
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return vmangos.ItemDeletePlan{}, err
	}
	return vmangos.PlanItemDelete(server, entry)
}

// DeleteItem removes item template entry and the shop and loot rows that name it, clears the quest
// columns that name it, and returns the SQL.
func (a *App) DeleteItem(entry int) (string, error) {
	if a.LyraCore().URL != "" {
		return "", errors.New("deleting an item is not supported on a LyraCore realm; its Operator reducers have no item delete")
	}
	server, _, err := a.serverForWrite()
	if err != nil {
		return "", err
	}
	sql, err := vmangos.DeleteItem(server, entry)
	if err == nil {
		a.stale.AddItem(uint32(entry))
		a.forgetStale()
		a.reloadWorld("DeleteItem")
	}
	return sql, err
}

// ListItemKinds lists the kinds of item (class, subclass, inventory type) the world database has, for
// the item editor's New item.
func (a *App) ListItemKinds() ([]vmangos.ItemKind, error) {
	if realm, err := a.lyraRealm(); err != nil {
		return nil, err
	} else if realm != nil {
		return vmangos.ListLyraItemKinds(realm)
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.ListItemKinds(server)
}

// CreateItemOfKind adds an item named name of a kind, with the usual basics of that kind's items and
// no stats, and returns its entry.
func (a *App) CreateItemOfKind(class, subclass, invType int, name string) (int, error) {
	if realm, err := a.lyraRealm(); err != nil {
		return 0, err
	} else if realm != nil {
		if a.sandboxed() {
			return 0, errSandboxed
		}
		return vmangos.CreateLyraItemOfKind(realm, vmangos.ItemKind{Class: class, Subclass: subclass, InvType: invType}, name)
	}
	server, _, err := a.serverForWrite()
	if err != nil {
		return 0, err
	}
	return records.CreateItemOfKind(a.recordHost(server, ""), vmangos.ItemKind{Class: class, Subclass: subclass, InvType: invType}, name)
}

// ItemModelLook is an item display on a character of race and sex (0 male, 1 female) as an item of
// inventory type invType is held or worn, and the item's model alone.
func (a *App) ItemModelLook(display, invType, race, sex int) (vmangos.ItemLook, error) {
	dataDir, err := a.clientDataDir()
	if err != nil {
		return vmangos.ItemLook{}, err
	}
	return vmangos.ItemModelLook(dataDir, display, invType, race, sex)
}

// ListItemDisplays lists the client's item displays with their icons and the items that use them,
// for the item editor's look picker.
func (a *App) ListItemDisplays() ([]vmangos.ItemDisplayEntry, error) {
	if realm, dataDir, err := a.lyraRealmAndData(); err != nil {
		return nil, err
	} else if realm != nil {
		return vmangos.ListLyraItemDisplays(realm, dataDir)
	}
	dataDir, err := a.clientDataDir()
	if err != nil {
		return nil, err
	}
	server := a.VmangosPath()
	return vmangos.ListItemDisplays(server, dataDir)
}

// ListItemIcons lists the client's icons (names under Interface\Icons), for the item editor's icon picker.
func (a *App) ListItemIcons() ([]string, error) {
	dataDir, err := a.clientDataDir()
	if err != nil {
		return nil, err
	}
	return vmangos.ListItemIcons(dataDir)
}

// ItemDisplayVariant is the item display showing display's model with icon ("" keeps its own) and
// shot visual (-1 keeps its own). When the client has none, it is added to ItemDisplayInfo.dbc in
// Meld's patch, queued while the game runs on Windows; added says so.
func (a *App) ItemDisplayVariant(display int, icon string, visual int) (vmangos.IconDisplay, error) {
	dataDir, err := a.clientDataDir()
	if err != nil {
		return vmangos.IconDisplay{}, err
	}
	id, dbc, err := vmangos.ItemDisplayVariant(dataDir, display, icon, visual)
	if err != nil || dbc == nil {
		return vmangos.IconDisplay{ID: id}, err
	}
	if _, err := a.installClientFiles(dataDir, []mpq.File{{Name: vmangos.ItemDisplayPath, Data: dbc}}); err != nil {
		return vmangos.IconDisplay{}, err
	}
	vmangos.ForgetItemDisplays()
	return vmangos.IconDisplay{ID: id, Added: true}, nil
}

// EquipBonuses lists the bonuses an item's Equip effect can give (healing, spell damage, crit…) with
// the client's spell for each amount, for the item editor's Stats tab.
func (a *App) EquipBonuses() ([]vmangos.EquipBonusKind, error) {
	if realm, dataDir, err := a.lyraRealmAndData(); err != nil {
		return nil, err
	} else if realm != nil {
		return vmangos.LyraEquipBonuses(realm, dataDir)
	}
	dataDir, err := a.clientDataDir()
	if err != nil {
		return nil, err
	}
	server := a.VmangosPath()
	return vmangos.EquipBonuses(server, dataDir)
}

var sqlFilters = []fileFilter{{DisplayName: "SQL script (*.sql)", Pattern: "*.sql"}}

// ExportItems asks where to save an SQL script of items and writes their item_template rows there.
// Returns the path, or "" if cancelled.
func (a *App) ExportItems(entries []int, suggested string) (string, error) {
	if a.LyraCore().URL != "" {
		return "", errors.New("SQL item import and export are not supported for LyraCore realms")
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return "", err
	}
	script, err := vmangos.ExportItems(server, entries)
	if err != nil {
		return "", err
	}
	path, err := a.saveFile(dialogOptions{Title: "Export Items", DefaultFilename: suggested + ".sql", Filters: sqlFilters})
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(script), 0o644)
}

// OpenItemsDialog asks for an SQL script of items to import. Returns "" if cancelled.
func (a *App) OpenItemsDialog() (string, error) {
	return a.openFile(dialogOptions{Title: "Import Items", Filters: sqlFilters})
}

// PlanItemImport says what importing the items of the SQL script at path would write.
func (a *App) PlanItemImport(path string) (vmangos.ItemImport, error) {
	if a.LyraCore().URL != "" {
		return vmangos.ItemImport{}, errors.New("SQL item import and export are not supported for LyraCore realms")
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return vmangos.ItemImport{}, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return vmangos.ItemImport{}, err
	}
	return vmangos.PlanItemImport(server, string(b))
}

// ImportItems writes the items of the SQL script at path into the world database and returns their
// entries.
func (a *App) ImportItems(path string) ([]int, error) {
	if a.LyraCore().URL != "" {
		return nil, errors.New("SQL item import and export are not supported for LyraCore realms")
	}
	server, _, err := a.serverForWrite()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return records.ImportItems(a.recordHost(server, ""), string(b))
}

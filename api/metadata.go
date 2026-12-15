package api

import (
	"encoding/json"
	"fmt"
	"io"

	"aiolimas/db"
	"aiolimas/logging"
	"aiolimas/metadata"
	"aiolimas/types"
	"aiolimas/util"
)

func FetchLocation(ctx RequestContext) {
	m := ctx.PP["id"].(db_types.MetadataEntry)
	provider := ctx.PP.Get("provider", "").(string)
	providerIDOverride := ctx.PP.Get("provider-id", "").(string)

	providerID := m.ProviderID
	if providerIDOverride != "" {
		providerID = providerIDOverride
	}

	if provider == "" {
		info, _ := db.GetInfoEntryById(actx2dctx(ctx), m.ItemId)
		provider = metadata.DetermineBestLocationProvider(&info, &m)
	}

	if provider == "" {
		util.WError(ctx.W, 400, "could not determine a good location provider")
		return
	}

	location, err := metadata.GetLocation(providerID, ctx.Uid, provider)
	if err != nil {
		util.WError(ctx.W, 500, "could not get location: %s", err.Error())
		return
	}

	entry, _ := db.GetInfoEntryById(actx2dctx(ctx), m.ItemId)
	entry.Location = location

	err = db.UpdateInfoEntry(ctx.Uid, &entry)
	if err != nil {
		util.WError(ctx.W, 500, "failed to update entry location: %s", err.Error())
		return
	}
	ctx.W.WriteHeader(200)
	ctx.W.Write([]byte(location))
}

func FetchMetadataForEntry(ctx RequestContext) {
	pp := ctx.PP
	w := ctx.W
	req := ctx.Req
	mainEntry := pp["id"].(db_types.InfoEntry)

	metadataEntry, err := db.GetMetadataForItemId(actx2dctx(ctx), mainEntry.ItemId)
	if err != nil {
		util.WError(w, 500, "%s\n", err.Error())
		return
	}

	providerOverride := req.URL.Query().Get("provider")
	if !metadata.IsValidProvider(providerOverride) {
		providerOverride = ""
	}

	newMeta, err := metadata.GetMetadata(&metadata.GetMetadataInfo{
		Entry:         &mainEntry,
		MetadataEntry: &metadataEntry,
		Override:      providerOverride,
		Uid:           ctx.Uid,
	})
	if err != nil {
		util.WError(w, 500, "%s\n", err.Error())
		return
	}
	newMeta.ItemId = mainEntry.ItemId
	newMeta.Uid = mainEntry.Uid
	err = db.UpdateMetadataEntry(ctx.Uid, &newMeta)
	if err != nil {
		util.WError(w, 500, "%s\n", err.Error())
		return
	}
	err = db.UpdateInfoEntry(ctx.Uid, &mainEntry)
	if err != nil {
		util.WError(w, 500, "%s\n", err.Error())
		return
	}

	data, err := newMeta.ToJson()
	if err != nil {
		util.WError(ctx.W, 500, "could not serialize new metadata (new metadata saved): %s", err.Error())
		return
	}

	w.WriteHeader(200)
	w.Write(data)
}

func RetrieveMetadataForEntry(ctx RequestContext) {
	pp := ctx.PP
	w := ctx.W
	entry := pp["id"].(db_types.MetadataEntry)

	data, err := json.Marshal(entry)
	if err != nil {
		util.WError(w, 500, "%s\n", err.Error())
		return
	}

	w.WriteHeader(200)
	w.Write(data)
}

func SetMetadataEntry(ctx RequestContext) {
	w := ctx.W
	req := ctx.Req
	defer req.Body.Close()

	data, err := io.ReadAll(req.Body)
	if err != nil {
		util.WError(w, 500, "Could not read body\n%s", err.Error())
		return
	}

	meta := ctx.PP["id"].(db_types.MetadataEntry)
	oldId := meta.ItemId

	err = json.Unmarshal(data, &meta)
	if err != nil {
		util.WError(w, 400, "Could not parse json\n%s", err.Error())
		return
	}

	meta.ItemId = oldId
	meta.Uid = ctx.Uid

	err = db.UpdateMetadataEntry(ctx.Uid, &meta)
	if err != nil {
		util.WError(w, 500, "Could not update metadata entry\n%s", err.Error())
		return
	}

	entry, err := db.GetMetadataForItemId(actx2dctx(ctx), meta.ItemId)
	if err != nil {
		util.WError(w, 500, "Could not retrieve updated entry (metadata)\n%s", err.Error())
		return
	}

	outJson, err := json.Marshal(entry)
	if err != nil {
		util.WError(w, 500, "Could not marshal new user entry\n%s", err.Error())
		return
	}

	w.WriteHeader(200)
	w.Write(outJson)
}

func SetThumbnail(ctx RequestContext) {
	body, err := io.ReadAll(ctx.Req.Body)
	if err != nil {
		util.WError(ctx.W, 500, "Could not read request body\n%s", err.Error())
	}

	entry := ctx.PP["id"].(db_types.MetadataEntry)
	entry.Thumbnail = string(body)
	db.UpdateMetadataEntry(ctx.Uid, &entry)
	success(ctx.W)
}

func ModMetadataEntry(ctx RequestContext) {
	pp := ctx.PP
	w := ctx.W
	metadataEntry := pp["id"].(db_types.MetadataEntry)

	metadataEntry.Rating = pp.Get("rating", metadataEntry.Rating).(float64)

	metadataEntry.Description = pp.Get("description", metadataEntry.Description).(string)

	metadataEntry.ReleaseYear = pp.Get("release-year", metadataEntry.ReleaseYear).(int64)

	metadataEntry.Thumbnail = pp.Get("thumbnail", metadataEntry.Thumbnail).(string)
	metadataEntry.MediaDependant = pp.Get("media-dependant", metadataEntry.MediaDependant).(string)
	metadataEntry.Datapoints = pp.Get("datapoints", metadataEntry.Datapoints).(string)

	err := db.UpdateMetadataEntry(ctx.Uid, &metadataEntry)
	if err != nil {
		util.WError(w, 500, "Could not update metadata entry\n%s", err.Error())
		return
	}

	success(w)
}

func ListMetadata(ctx RequestContext) {
	w := ctx.W
	items, err := db.ListMetadata(actx2dctx(ctx))
	if err != nil {
		util.WError(w, 500, "Could not fetch data\n%s", err.Error())
		return
	}
	w.WriteHeader(200)
	writeSQLRowResults(ctx.W, items)
	w.Write([]byte("\n"))
}

func IdentifyWithSearch(ctx RequestContext) {
	parsedParsms := ctx.PP
	w := ctx.W

	title := parsedParsms["title"].(string)
	search := metadata.IdentifyMetadata{
		Title:  title,
		ForUid: ctx.Uid,
	}

	infoList, provider, err := metadata.Identify(search, parsedParsms["provider"].(string))
	if err != nil {
		util.WError(w, 500, "Could not identify\n%s", err.Error())
		return
	}
	w.WriteHeader(200)
	w.Write([]byte(provider))
	w.Write([]byte("\x02")) // start of text
	for _, entry := range infoList {
		text, err := json.Marshal(entry)
		if err != nil {
			logging.ELog(err)
			continue
		}
		w.Write(text)
		w.Write([]byte("\n"))
	}
}

func FinalizeIdentification(ctx RequestContext) {
	parsedParams := ctx.PP
	w := ctx.W
	itemToApplyTo := parsedParams.Get("apply-to", db_types.InfoEntry{ItemId: 0}).(db_types.InfoEntry)
	id := parsedParams["identified-id"].(string)
	provider := parsedParams["provider"].(string)

	mediaType := parsedParams.Get("media-type", db_types.MediaTypes("")).(db_types.MediaTypes)

	data, err := metadata.GetMetadataById(id, ctx.Uid, provider, mediaType)
	if err != nil {
		util.WError(w, 500, "Could not get metadata\n%s", err.Error())
		return
	}

	if itemToApplyTo.ItemId != 0 {
		data.ItemId = itemToApplyTo.MetadataId
		data.Uid = itemToApplyTo.Uid
		err = db.UpdateMetadataEntry(ctx.Uid, &data)
		if err != nil {
			util.WError(w, 500, "Failed to update metadata\n%s", err.Error())
			return
		}
	}

	j, err := data.ToJson()
	if err != nil {
		util.WError(w, 500, "Failed to serialize metadata\n%s", err.Error());
		return
	}
	w.Write(j)
}

func MetadataID(ctx RequestContext) {
	switch ctx.Req.Method {
	case "GET":

		b, err := ctx.PP["id"].(db_types.MetadataEntry).ToJson()
		if err != nil {
			util.WError(ctx.W, 500, "Failed to serialize metadata: %s\n", err)
			return
		}
		ctx.W.WriteHeader(200)
		ctx.W.Write([]byte(b))
	default:
	}
}

func MetadataGeneral(ctx RequestContext) {
	switch ctx.Req.Method {
	case "QUERY":
		results, err := db.Search3(actx2dctx(ctx), ctx.PP["q"].(string), ctx.PP.Get("order-by", "").(string), "metadata", db_types.MetadataEntry{})
		if err != nil {
			util.WError(ctx.W, 500, "Failed make metadata query: %s\n", err.Error())
			return
		}

		ctx.W.WriteHeader(200)
		for _, r := range results {
			j, err := r.ToJson()
			if err != nil {
				logging.ELog(err)
				m := db_types.MetadataEntry{
					Title: "{FAILED}",
					Description: fmt.Sprintf("Failed to serialize: %s\n", err.Error()),
				}
				j, err = m.ToJson()
				if err != nil {
					//no fallback or else we'll be here forever
					logging.ELog(err)
				} else {
					ctx.W.Write([]byte(j))
					ctx.W.Write([]byte("\n"))
				}
				continue
			}
			ctx.W.Write([]byte(j))
			ctx.W.Write([]byte("\n"))
		}
	}
}

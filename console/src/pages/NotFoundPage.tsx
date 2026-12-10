import { SearchOffOutlined } from "@mui/icons-material";
import { Box, Button } from "@mui/material";
import { useNavigate } from "react-router-dom";

import { EmptyState } from "../components/AsyncState";

export default function NotFoundPage() {
  const navigate = useNavigate();
  return (
    <Box>
      <EmptyState
        icon={<SearchOffOutlined />}
        title="页面不存在"
        description="这个地址没有对应的控制台页面。"
        action={
          <Button variant="outlined" onClick={() => navigate("/")}>
            回到总览
          </Button>
        }
      />
    </Box>
  );
}
